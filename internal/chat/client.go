package chat

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/pedrosatin/ttv-tui/internal/catalog"
	"github.com/pedrosatin/ttv-tui/internal/config"
	"github.com/pedrosatin/ttv-tui/internal/platform"
)

// ErrAuthentication marks a refused chat login or incomplete credentials.
var ErrAuthentication = catalog.ErrChatAuthentication

// DefaultAddr is the production Twitch IRC over TLS endpoint.
const DefaultAddr = "irc.chat.twitch.tv:6697"

const (
	defaultCoalesceInterval = 50 * time.Millisecond
	defaultInitialBackoff   = 500 * time.Millisecond
	defaultMaxBackoff       = 30 * time.Second
	defaultDialTimeout      = 10 * time.Second
	defaultEventsBuffer     = 64
	scannerInitialBuf       = 8 * 1024
	scannerMaxBuf           = 64 * 1024
)

type queuedSend struct {
	req       catalog.ChatSendRequest
	timer     *time.Timer
	expiresAt time.Time
}

func (q queuedSend) stopTimer() {
	if q.timer != nil {
		q.timer.Stop()
	}
}

// DialFunc establishes a network connection to addr. Production uses TLS;
// tests inject a local TCP or net.Pipe dialer without network access.
type DialFunc func(ctx context.Context, addr string) (net.Conn, error)

// Options configures a chat Manager. Zero values select production defaults.
//
// Channel Switching Strategy:
// Calling JoinLogin(login) increments the session generation, cancels the previous
// session's context and closes its underlying connection immediately, and spawns
// a fresh isolated session for the new channel. This guarantees that buffered
// lines or late events from the old channel cannot leak into the new channel.
type Options struct {
	Addr             string
	Token            string
	Username         string
	Dial             DialFunc
	TLSConfig        *tls.Config
	CoalesceInterval time.Duration
	// PingInterval is the heartbeat cadence; PongTimeout is the reply allowance.
	// Any complete incoming IRC line counts as proof of life.
	PingInterval time.Duration
	PongTimeout  time.Duration
	// SendTimeout bounds total queue/confirmation time and each socket write.
	SendTimeout    time.Duration
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
	EventsBuffer   int
	MaxSendQueue   int
	RandNick       func() string
	Now            func() time.Time
	After          func(d time.Duration) <-chan time.Time
}

var _ catalog.Chat = (*Manager)(nil)

// Manager supervises at most one active channel chat session at a time.
type Manager struct {
	opts   Options
	events chan catalog.ChatEvent

	sessions  sync.WaitGroup
	closeOnce sync.Once
	mu        sync.Mutex
	gen       uint64
	channel   string
	cancel    context.CancelFunc
	done      chan struct{}
	closed    bool
	sendCh    chan struct{}
	pending   []queuedSend
	inFlight  []queuedSend
	limiter   *rateLimiter
	connected bool
}

// New creates a chat Manager with the given options.
func New(opts Options) *Manager {
	if opts.Addr == "" {
		opts.Addr = DefaultAddr
	}
	// Token com caractere de controle fica sem normalizar: o TrimSpace de
	// NormalizeToken cortaria um CR/LF das pontas e a validação não o recusaria.
	if !platform.HasControl(opts.Token) {
		opts.Token = config.NormalizeToken(opts.Token)
	}
	opts.Username = platform.LowerASCII(opts.Username)
	if opts.CoalesceInterval <= 0 {
		opts.CoalesceInterval = defaultCoalesceInterval
	}
	if opts.PingInterval <= 0 {
		opts.PingInterval = 15 * time.Second
	}
	if opts.PongTimeout <= 0 {
		opts.PongTimeout = 10 * time.Second
	}
	if opts.SendTimeout <= 0 {
		opts.SendTimeout = 10 * time.Second
	}
	if opts.InitialBackoff <= 0 {
		opts.InitialBackoff = defaultInitialBackoff
	}
	if opts.MaxBackoff <= 0 {
		opts.MaxBackoff = defaultMaxBackoff
	}
	if opts.EventsBuffer <= 0 {
		opts.EventsBuffer = defaultEventsBuffer
	}
	if opts.MaxSendQueue <= 0 {
		opts.MaxSendQueue = DefaultMaxSendQueue
	}
	if opts.RandNick == nil {
		opts.RandNick = randomJustinfanNick
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.After == nil {
		opts.After = time.After
	}
	if opts.Dial == nil {
		tlsCfg := opts.TLSConfig
		opts.Dial = func(ctx context.Context, addr string) (net.Conn, error) {
			d := &net.Dialer{Timeout: defaultDialTimeout}
			cfg := tlsCfg
			if cfg == nil {
				host, _, err := net.SplitHostPort(addr)
				if err != nil {
					host = "irc.chat.twitch.tv"
				}
				cfg = &tls.Config{
					ServerName: host,
					MinVersion: tls.VersionTLS12,
				}
			} else {
				cfg = cfg.Clone()
			}
			tlsDialer := tls.Dialer{
				NetDialer: d,
				Config:    cfg,
			}
			conn, err := tlsDialer.DialContext(ctx, "tcp", addr)
			if err != nil {
				return nil, fmt.Errorf("chat: tls dial %s: %w", addr, err)
			}
			return conn, nil
		}
	}
	return &Manager{
		opts:    opts,
		events:  make(chan catalog.ChatEvent, opts.EventsBuffer),
		limiter: newRateLimiter(opts.Now),
	}
}

// HasToken reports whether the Manager is configured with a user access token.
func (m *Manager) HasToken() bool {
	return m.opts.Token != ""
}

// Username returns the normalized login of the authenticated user, if any.
func (m *Manager) Username() string {
	return m.opts.Username
}

// Capabilities returns the declared chat features for Twitch.
func (m *Manager) Capabilities() catalog.ChatCapabilities {
	return catalog.TwitchChatCapabilities
}

// Events returns the stream of SessionEvents emitted by the manager.
func (m *Manager) Events() <-chan catalog.ChatEvent {
	return m.events
}

// Generation returns the active session generation.
func (m *Manager) Generation() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gen
}

// Channel returns the normalized login of the currently active channel.
func (m *Manager) Channel() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.channel
}

// NextNonce allocates a unique outbound message nonce for tracking delivery.
func (m *Manager) NextNonce() string {
	return rand.Text()
}

// Send enqueues an outbound message tied to req.Generation and req.Channel.
//
// Rules enforced:
//  1. Without an access token, returns ErrNoToken immediately.
//  2. Empty/whitespace-only bodies return ErrEmptyMessage without touching the wire.
//  3. If the session generation or channel has already changed since the message
//     was composed, the message is discarded and never transmitted to the new
//     session: RejectChannelSwitched for another channel, RejectReconnected for
//     a new session on the same one.
//  4. If the 20 msgs / 30s window or queue capacity is exceeded, the excess message
//     is discarded with RejectRateLimited rather than queued unboundedly.
func (m *Manager) Send(req catalog.ChatSendRequest) (catalog.ChatSendStatusUpdate, error) {
	body := catalog.SanitizeOutboundBody(req.Body)
	if body == "" {
		return catalog.ChatSendStatusUpdate{}, ErrEmptyMessage
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return catalog.ChatSendStatusUpdate{}, ErrSessionClosed
	}
	if m.opts.Token == "" {
		gen := m.gen
		ch := m.channel
		m.mu.Unlock()
		upd := catalog.ChatSendStatusUpdate{
			Generation: gen,
			Channel:    ch,
			Nonce:      req.Nonce,
			Body:       body,
			Status:     catalog.ChatDeliveryRejected,
			Reason:     catalog.ChatRejectUnauthenticated,
		}
		return upd, ErrNoToken
	}

	reqChan := normalizeChannel(req.Channel)
	if m.channel == "" || m.sendCh == nil {
		m.mu.Unlock()
		return catalog.ChatSendStatusUpdate{}, ErrNoActiveChannel
	}

	if (req.Generation != 0 && req.Generation != m.gen) || (reqChan != "" && reqChan != m.channel) {
		activeGen := m.gen
		activeChan := m.channel
		m.mu.Unlock()
		reason := catalog.ChatRejectChannelSwitched
		if reqChan == "" || reqChan == activeChan {
			reason = catalog.ChatRejectReconnected
		}
		upd := catalog.ChatSendStatusUpdate{
			Generation: activeGen,
			Channel:    activeChan,
			Nonce:      req.Nonce,
			Body:       body,
			Status:     catalog.ChatDeliveryDiscarded,
			Reason:     reason,
		}
		m.emitUpdate(activeGen, activeChan, upd)
		return upd, ErrChannelSwitched
	}

	if req.Nonce == "" {
		req.Nonce = m.NextNonce()
	}
	req.Generation = m.gen
	req.Channel = m.channel
	req.Body = body

	if !m.connected {
		gen, ch := m.gen, m.channel
		m.mu.Unlock()
		upd := catalog.ChatSendStatusUpdate{Generation: gen, Channel: ch, Nonce: req.Nonce, Body: body, Status: catalog.ChatDeliveryDiscarded, Reason: catalog.ChatRejectConnectionLost}
		return upd, ErrDisconnected
	}
	pendingCount := len(m.pending)
	if pendingCount >= m.opts.MaxSendQueue {
		gen := m.gen
		ch := m.channel
		m.mu.Unlock()
		upd := catalog.ChatSendStatusUpdate{
			Generation: gen,
			Channel:    ch,
			Nonce:      req.Nonce,
			Body:       body,
			Status:     catalog.ChatDeliveryDiscarded,
			Reason:     catalog.ChatRejectRateLimited,
		}
		m.emitUpdate(gen, ch, upd)
		return upd, ErrRateLimited
	}

	if _, ok := m.limiter.NextAllowed(req.Channel, pendingCount); !ok {
		gen := m.gen
		ch := m.channel
		m.mu.Unlock()
		upd := catalog.ChatSendStatusUpdate{
			Generation: gen,
			Channel:    ch,
			Nonce:      req.Nonce,
			Body:       body,
			Status:     catalog.ChatDeliveryDiscarded,
			Reason:     catalog.ChatRejectRateLimited,
		}
		m.emitUpdate(gen, ch, upd)
		return upd, ErrRateLimited
	}

	sendCh := m.sendCh
	q := queuedSend{
		req:       req,
		expiresAt: time.Now().Add(m.opts.SendTimeout),
	}
	q.timer = time.AfterFunc(m.opts.SendTimeout, func() {
		select {
		case sendCh <- struct{}{}:
		default:
		}
	})
	m.pending = append(m.pending, q)
	gen := m.gen
	ch := m.channel
	m.mu.Unlock()

	select {
	case sendCh <- struct{}{}:
	default:
	}
	return catalog.ChatSendStatusUpdate{
		Generation: gen,
		Channel:    ch,
		Nonce:      req.Nonce,
		Body:       body,
		Status:     catalog.ChatDeliverySending,
	}, nil
}

// Join starts the session for the Twitch channel ch. IRC wants the login in
// lower case without "#", so that normalization lives here and not in callers.
// Um login fora da gramática da Twitch é recusado com ErrInvalidChannel.
func (m *Manager) Join(ctx context.Context, ch catalog.Channel) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("chat: join canceled: %w", err)
	}
	login := ch.Login
	if login == "" {
		login = ch.StableID()
	}
	return m.JoinLogin(login)
}

// JoinLogin cancels any previous session (including any pending reconnect
// backoff), increments the generation counter, discards any unsent messages
// from the old channel, and starts a new session for channelLogin.
// channelLogin fora da gramática da Twitch devolve ErrInvalidChannel antes de
// qualquer efeito: a sessão anterior segue intacta e nada vai para o socket.
func (m *Manager) JoinLogin(channelLogin string) (uint64, error) {
	ch, err := ircChannel(channelLogin)
	if err != nil {
		return 0, err
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return 0, fmt.Errorf("chat: manager closed")
	}
	prevCancel := m.cancel
	prevDone := m.done
	prevSendCh := m.sendCh
	prevChannel := m.channel
	discarded := m.collectPendingLocked(prevSendCh)

	m.connected = false
	m.gen++
	gen := m.gen
	m.channel = ch
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	sendCh := make(chan struct{}, m.opts.MaxSendQueue)
	m.cancel = cancel
	m.done = done
	m.sendCh = sendCh
	m.sessions.Add(1)
	m.mu.Unlock()

	if prevCancel != nil {
		prevCancel()
	}
	if prevDone != nil {
		<-prevDone
	}

	m.mu.Lock()
	lateDiscarded := m.collectPendingLocked(prevSendCh)
	m.mu.Unlock()
	discarded = append(discarded, lateDiscarded...)

	m.drainStaleEvents(gen)

	if len(discarded) > 0 && prevChannel != "" {
		reason := catalog.ChatRejectChannelSwitched
		if prevChannel == ch {
			reason = catalog.ChatRejectReconnected
		}
		updates := make([]catalog.ChatSendStatusUpdate, 0, len(discarded))
		for _, req := range discarded {
			updates = append(updates, catalog.ChatSendStatusUpdate{
				Generation: gen,
				Channel:    ch,
				Nonce:      req.Nonce,
				Body:       req.Body,
				Status:     catalog.ChatDeliveryDiscarded,
				Reason:     reason,
			})
		}
		m.emit(ctx, catalog.ChatEvent{
			Generation:  gen,
			Channel:     ch,
			State:       catalog.ChatStateConnecting,
			Anonymous:   m.opts.Token == "",
			SendUpdates: updates,
		})
	}

	go m.runSession(ctx, done, gen, ch, sendCh)
	return gen, nil
}

func (m *Manager) collectPendingLocked(sendCh chan struct{}) []catalog.ChatSendRequest {
	var out []catalog.ChatSendRequest
	drain := func(q []queuedSend) {
		for _, item := range q {
			item.stopTimer()
			out = append(out, item.req)
		}
	}
	drain(m.pending)
	m.pending = nil
	drain(m.inFlight)
	m.inFlight = nil
	if sendCh != nil {
		for {
			select {
			case <-sendCh:
			default:
				return out
			}
		}
	}
	return out
}

// Reconnect restarts the session for the current channel under a new generation.
func (m *Manager) Reconnect() (uint64, error) {
	m.mu.Lock()
	ch := m.channel
	m.mu.Unlock()
	if ch == "" {
		return 0, fmt.Errorf("chat: no active channel to reconnect")
	}
	return m.JoinLogin(ch)
}

// Stop cancels the active session and waits for its goroutine to exit.
func (m *Manager) Stop() {
	m.mu.Lock()
	cancel := m.cancel
	done := m.done
	m.collectPendingLocked(m.sendCh)
	m.sendCh = nil
	m.channel = ""
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// Close stops the active session and closes the Events channel.
func (m *Manager) Close() {
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closed = true
		cancel := m.cancel
		done := m.done
		m.collectPendingLocked(m.sendCh)
		m.sendCh = nil
		m.channel = ""
		m.mu.Unlock()

		if cancel != nil {
			cancel()
		}
		if done != nil {
			<-done
		}
		// Join registers each session before releasing mu, including sessions
		// still waiting for their predecessor to finish.
		m.sessions.Wait()
		close(m.events)
	})
}

func (m *Manager) drainStaleEvents(minGen uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	for {
		select {
		case ev := <-m.events:
			if ev.Generation >= minGen {
				select {
				case m.events <- ev:
				default:
				}
				return
			}
		default:
			return
		}
	}
}

func (m *Manager) isCurrentGen(gen uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.closed && m.gen == gen
}

func (m *Manager) emitUpdate(gen uint64, channel string, upd catalog.ChatSendStatusUpdate) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.gen != gen {
		return
	}
	ch := m.events
	anon := m.opts.Token == ""

	ev := catalog.ChatEvent{
		Generation:  gen,
		Channel:     channel,
		Anonymous:   anon,
		SendUpdates: []catalog.ChatSendStatusUpdate{upd},
	}
	select {
	case ch <- ev:
	default:
	}
}

func (m *Manager) emit(ctx context.Context, ev catalog.ChatEvent) {
	if !m.isCurrentGen(ev.Generation) {
		return
	}
	select {
	case <-ctx.Done():
		return
	default:
	}

	m.mu.Lock()
	if m.closed || m.gen != ev.Generation {
		m.mu.Unlock()
		return
	}
	ch := m.events
	m.mu.Unlock()

	select {
	case ch <- ev:
	case <-ctx.Done():
	}
}

func (m *Manager) runSession(ctx context.Context, done chan struct{}, gen uint64, channel string, sendCh <-chan struct{}) {
	defer m.sessions.Done()
	defer close(done)

	if err := config.ValidateCredentials(m.opts.Token, m.opts.Username); err != nil {
		m.emit(ctx, catalog.ChatEvent{Generation: gen, Channel: channel, State: catalog.ChatStateError, Err: fmt.Errorf("irc credentials: %w", err)})
		return
	}
	anon := m.opts.Token == ""
	roomState := catalog.ChatRoomState{FollowersOnly: -1}

	m.emit(ctx, catalog.ChatEvent{
		Generation: gen,
		Channel:    channel,
		State:      catalog.ChatStateConnecting,
		Anonymous:  anon,
	})

	if !anon && m.opts.Username == "" {
		m.emit(ctx, catalog.ChatEvent{Generation: gen, Channel: channel, State: catalog.ChatStateError, Err: ErrAuthentication})
		return
	}

	backoff := m.opts.InitialBackoff
	attempt := 0
	refusals := 0

	for {
		if ctx.Err() != nil {
			return
		}

		connectedOnce, err := m.connectAndServe(ctx, gen, channel, anon, &roomState, sendCh)
		if ctx.Err() != nil {
			return
		}
		if connectedOnce {
			backoff = m.opts.InitialBackoff
			attempt = 0
			refusals = 0
		}

		m.mu.Lock()
		var failed []catalog.ChatSendRequest
		if m.gen == gen {
			m.connected = false
			failed = m.collectPendingLocked(m.sendCh)
		}
		m.mu.Unlock()
		failedUpdates := make([]catalog.ChatSendStatusUpdate, 0, len(failed))
		for _, req := range failed {
			failedUpdates = append(failedUpdates, catalog.ChatSendStatusUpdate{Generation: gen, Channel: channel, Nonce: req.Nonce, Body: req.Body, Status: catalog.ChatDeliveryDiscarded, Reason: catalog.ChatRejectConnectionLost})
		}
		if errors.Is(err, ErrAuthentication) {
			refusals++
			if refusals >= 3 {
				m.emit(ctx, catalog.ChatEvent{Generation: gen, Channel: channel, State: catalog.ChatStateError, Err: ErrAuthentication, SendUpdates: failedUpdates})
				return
			}
		}
		attempt++
		wait := backoff
		if wait > m.opts.MaxBackoff {
			wait = m.opts.MaxBackoff
		}

		m.emit(ctx, catalog.ChatEvent{
			Generation:  gen,
			Channel:     channel,
			State:       catalog.ChatStateReconnecting,
			Anonymous:   anon,
			Err:         err,
			Attempt:     attempt,
			NextBackoff: wait,
			SendUpdates: failedUpdates,
		})

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		backoff *= 2
		if backoff > m.opts.MaxBackoff {
			backoff = m.opts.MaxBackoff
		}
	}
}

func (m *Manager) matchInFlight(nonce, user string) (catalog.ChatSendRequest, bool) {
	if m.opts.Username == "" || !strings.EqualFold(user, m.opts.Username) {
		return catalog.ChatSendRequest{}, false
	}
	return m.matchInFlightByUserState(nonce)
}

func (m *Manager) matchInFlightByUserState(nonce string) (catalog.ChatSendRequest, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if nonce != "" {
		for i, q := range m.inFlight {
			if q.req.Nonce == nonce {
				q.stopTimer()
				m.inFlight = append(m.inFlight[:i], m.inFlight[i+1:]...)
				return q.req, true
			}
		}
	}
	return catalog.ChatSendRequest{}, false
}

func (m *Manager) popEarliestInFlight() (catalog.ChatSendRequest, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.inFlight) == 0 {
		return catalog.ChatSendRequest{}, false
	}
	q := m.inFlight[0]
	q.stopTimer()
	m.inFlight = m.inFlight[1:]
	return q.req, true
}

func (m *Manager) writeHandshake(w io.Writer, channel string, anon bool) (string, error) {
	nick := m.opts.Username
	if err := config.ValidateCredentials(m.opts.Token, nick); err != nil {
		return "", fmt.Errorf("irc credentials: %w", err)
	}
	token := config.NormalizeToken(m.opts.Token)
	if !anon && (token == "" || nick == "") {
		return "", ErrAuthentication
	}
	var b strings.Builder
	b.WriteString("CAP REQ :twitch.tv/tags twitch.tv/commands\r\n")
	if !anon {
		fmt.Fprintf(&b, "PASS oauth:%s\r\n", token)
		fmt.Fprintf(&b, "NICK %s\r\n", nick)
	} else {
		nick = m.opts.RandNick()
		if nick == "" {
			nick = "justinfan12345"
		}
		if !platform.ValidTwitchLogin(platform.LowerASCII(nick)) {
			return "", fmt.Errorf("invalid anonymous IRC username")
		}
		fmt.Fprintf(&b, "NICK %s\r\n", nick)
	}
	ch, err := ircChannel(channel)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&b, "JOIN #%s\r\n", ch)

	if _, err := io.WriteString(w, b.String()); err != nil {
		return "", fmt.Errorf("write irc handshake: %w", err)
	}
	return nick, nil
}

// ircChannel devolve o login de raw na forma do IRC, em minúsculas e sem o "#"
// inicial, ou ErrInvalidChannel quando o resto foge de ^[a-z0-9_]{1,25}$. É a
// última barreira antes do protocolo: CR, LF, NUL, espaço, vírgula ou "#" no
// meio virariam linha ou alvo extra na conexão autenticada, então o valor é
// recusado, não limpo. O erro não repete o valor recebido.
func ircChannel(raw string) (string, error) {
	ch := platform.LowerASCII(strings.TrimPrefix(raw, "#"))
	if !platform.ValidTwitchLogin(ch) {
		return "", ErrInvalidChannel
	}
	return ch, nil
}

// normalizeChannel só compara canais (pedido de envio, limite por canal); o que
// vai para o protocolo passa por ircChannel.
func normalizeChannel(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "#")
	return s
}

func randomJustinfanNick() string {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "justinfan42424"
	}
	n := binary.LittleEndian.Uint32(buf[:])%90000 + 10000
	return fmt.Sprintf("justinfan%d", n)
}

func (m *Manager) expireSends(gen uint64, channel string) []catalog.ChatSendStatusUpdate {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gen != gen {
		return nil
	}
	now := time.Now()
	var updates []catalog.ChatSendStatusUpdate
	expire := func(queue []queuedSend) []queuedSend {
		kept := queue[:0]
		for _, q := range queue {
			if !q.expiresAt.IsZero() && !now.Before(q.expiresAt) {
				q.stopTimer()
				updates = append(updates, catalog.ChatSendStatusUpdate{Generation: gen, Channel: channel, Nonce: q.req.Nonce, Body: q.req.Body, Status: catalog.ChatDeliveryDiscarded, Reason: catalog.ChatRejectTimeout})
			} else {
				kept = append(kept, q)
			}
		}
		return kept
	}
	m.pending = expire(m.pending)
	m.inFlight = expire(m.inFlight)
	return updates
}
