package catalog

// PlayerState is a playback lifecycle state. Values match the product vocabulary;
// the zero value means nothing is playing.
type PlayerState string

const (
	PlayerStateNone     PlayerState = ""
	PlayerStateStarting PlayerState = "iniciando"
	PlayerStatePlaying  PlayerState = "tocando"
	PlayerStatePaused   PlayerState = "pausado"
	PlayerStateBreak    PlayerState = "intervalo"
	PlayerStateError    PlayerState = "erro"
	PlayerStateEnded    PlayerState = "encerrado"
)

// PlayerFailure classifies why playback could not start or stopped with an error.
// The UI turns each class into a localized message with the next step; the
// original streamlink/mpv line stays in player.Event.LastLine as the technical detail.
type PlayerFailure string

const (
	// PlayerFailureNone means no classified failure (normal states, or no evidence).
	PlayerFailureNone PlayerFailure = ""
	// PlayerFailureOffline: streamlink found no playable stream (channel offline or
	// inexistent). Retrying right away is pointless; pick another channel.
	PlayerFailureOffline PlayerFailure = "offline"
	// PlayerFailureNetwork: connection refused, DNS, proxy, TLS or unreachable network.
	PlayerFailureNetwork PlayerFailure = "network"
	// PlayerFailureTimeout: a connection or read timed out, or mpv never opened its
	// IPC socket within SocketWait.
	PlayerFailureTimeout PlayerFailure = "timeout"
	// PlayerFailureStreamlinkMissing: the streamlink executable is not installed.
	PlayerFailureStreamlinkMissing PlayerFailure = "streamlink_missing"
	// PlayerFailureMPVMissing: the mpv executable is not installed.
	PlayerFailureMPVMissing PlayerFailure = "mpv_missing"
	// PlayerFailureNoPlugin: streamlink has no plugin capable of handling the URL.
	PlayerFailureNoPlugin PlayerFailure = "no_plugin"
	// PlayerFailureBlocked: the site answered HTTP 403 to streamlink, as an anti-bot
	// wall does. The connection worked; the request was refused.
	PlayerFailureBlocked PlayerFailure = "blocked"
	// PlayerFailureBrowserMissing: the site answered HTTP 403 and streamlink could
	// not start the Chromium-based browser that solves the challenge: none was
	// found, or the configured path is not an executable. The Kick plugin of
	// streamlink 8.x does this when its API refuses the request.
	PlayerFailureBrowserMissing PlayerFailure = "browser_missing"
	// PlayerFailureVOD: streamlink refused an on-demand video that its plugin does
	// not play (YouTube VOD: "This plugin does not support VOD content").
	PlayerFailureVOD PlayerFailure = "vod"
	// PlayerFailureBotCheck: the site presented a bot verification challenge
	// (YouTube LOGIN_REQUIRED: "Sign in to confirm you're not a bot").
	PlayerFailureBotCheck PlayerFailure = "bot_check"
	// PlayerFailureLoginRequired: the stream requires a platform account sign-in
	// (age-restricted, members-only, or private) rather than a bot check.
	PlayerFailureLoginRequired PlayerFailure = "login_required"
	// PlayerFailureStreamlinkBroken: this streamlink build failed on its own, not
	// because of the channel or the network: a plugin or Python runtime error,
	// or a binary that cannot run. It is the only class that immediately counts
	// against a freshly updated managed streamlink (see BlamesStreamlink).
	PlayerFailureStreamlinkBroken PlayerFailure = "streamlink_broken"
	// PlayerFailureUnrecognizedExit: streamlink exited with an error status before
	// any stream reached the player, and no output line explained it as the
	// channel, the network, or a known build defect. A single occurrence may
	// come from a pasted link's server; during a managed update trial the app
	// only blames the build when this repeats on two different channels (see
	// ADR 0014).
	PlayerFailureUnrecognizedExit PlayerFailure = "unrecognized_exit"
	// PlayerFailureUnknown: an error without a recognized cause.
	PlayerFailureUnknown PlayerFailure = "unknown"
)

// BlamesStreamlink reports whether f is immediate evidence that the streamlink
// build in use is broken. Offline channels, network and timeout failures, a URL
// no plugin handles, a request the site refused, missing tools, unclassified
// errors and an unrecognized non-zero exit say nothing conclusive about the
// build on their own, so they never count here: an update must not be undone
// because the channel is offline or the network is down. Unrecognized exits
// are tracked separately during a trial (two distinct channels).
func (f PlayerFailure) BlamesStreamlink() bool {
	return f == PlayerFailureStreamlinkBroken
}
