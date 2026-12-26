# ttv-tui

[![CI](https://github.com/pedrosatin/ttv-tui/actions/workflows/ci.yml/badge.svg)](https://github.com/pedrosatin/ttv-tui/actions/workflows/ci.yml)

[English](../README.md)

Assista a lives da Twitch, da Kick e do YouTube pelo terminal, com o chat ao lado da lista de canais e sem abrir o navegador. O vídeo toca pelo `streamlink` e pelo `mpv`, e você não precisa de conta para assistir nem para ler o chat.

![Demonstração: as categorias ao vivo, um filtro por League of Legends, a lista de canais dela e o canal mais assistido abrindo. A barra de status avisa que o vídeo abriu numa janela separada do mpv, e o chat anônimo vai aparecendo à direita](img/demo.pt-BR.gif)

- **Dois catálogos na mesma lista.** Navegue e busque categorias e canais ao vivo na Twitch e aperte `p` para ver os da Kick. As lives do YouTube abrem por URL ou `@canal`.
- **Twitch sem anúncio.** O `streamlink` descarta os trechos de anúncio, e a barra de status conta quanto falta para o vídeo voltar.
- **Prévia antes de abrir.** O `Space` toca o canal destacado, no mudo e na menor qualidade.
- **Tudo pelo teclado.** Favoritos, recentes, filtros, qualidade do vídeo e layout têm uma tecla cada, e você pode trocar o mapa.
- **Janela única, se preferir.** No Linux amd64 e no Windows x64, o `ttv-tui-window` põe a lista, o vídeo e o chat lado a lado.

<details>
<summary>Mais capturas</summary>

No terminal, o vídeo toca numa janela própria do `mpv`. [Este quadro](img/demo.pt-BR.png) mostra essa janela ao lado do terminal, na mesma gravação. A demonstração é uma sessão real, sem conta; [tools/demo](../tools/demo/README.md) grava de novo.

Um canal de xadrez tocando, com a lista de canais à esquerda e o chat ao vivo à direita:

![Um canal de xadrez tocando, com a lista de canais à esquerda e o chat ao vivo à direita](img/watching.pt-BR.svg)

Categorias ao vivo, a primeira tela:

![A lista de categorias ao vivo, ordenada por espectadores](img/categories.pt-BR.svg)

Ajuda de atalhos, aberta com `?`:

![A sobreposição com os atalhos de teclado](img/help.pt-BR.svg)

</details>

## Instalação

Para tocar vídeo, você precisa do [`streamlink` e do `mpv`](#instalação-e-problemas-comuns). No Linux e no Windows, o app baixa o `streamlink` na primeira reprodução se ele não estiver instalado.

**Linux e macOS**

```bash
curl -fsSL https://raw.githubusercontent.com/pedrosatin/ttv-tui/main/packaging/install.sh | bash
```

**Homebrew**

```bash
brew install pedrosatin/tap/ttv-tui
```

**Windows x64**

```powershell
scoop bucket add pedrosatin https://github.com/pedrosatin/scoop-bucket.git
scoop install pedrosatin/ttv-tui
```

<details>
<summary>Outras formas de instalar: script do PowerShell, Go, Arch Linux, arquivo da release</summary>

**Script do Windows.** A partir de um checkout, no PowerShell. Ele faz as mesmas conferências do script de Linux e macOS. A janela única toca o vídeo sem o `mpv`, e só o modo terminal precisa dele:

```powershell
.\packaging\install.ps1
winget install --id shinchiro.mpv -e
winget install --id streamlink.streamlink -e
```

**Arquivo da release.** Baixe o arquivo do seu sistema e o `checksums.txt` na [release mais recente](https://github.com/pedrosatin/ttv-tui/releases/latest). Confira o SHA-256 com `sha256sum`, `shasum -a 256` ou `Get-FileHash -Algorithm SHA256`. Com o [GitHub CLI](https://cli.github.com/) instalado e autenticado (`gh auth login`), confira também a proveniência do build contra o workflow de release:

```bash
gh attestation verify ttv-tui_<versão>_<os>_<arch>.tar.gz \
  --repo pedrosatin/ttv-tui \
  --signer-workflow pedrosatin/ttv-tui/.github/workflows/release.yml
```

Depois coloque o `ttv-tui` no `PATH`.

**Go 1.27 ou mais novo:**

```bash
go install github.com/pedrosatin/ttv-tui/cmd/ttv-tui@latest
```

**Arch Linux.** O pacote do AUR ainda não foi publicado. Compile pelo PKGBUILD, que no x86_64 também instala o `ttv-tui-window`:

```bash
cd packaging && makepkg -si
```

**Pelo código-fonte:**

```bash
git clone https://github.com/pedrosatin/ttv-tui.git && cd ttv-tui
CGO_ENABLED=0 go build -o ~/.local/bin/ttv-tui ./cmd/ttv-tui
```

Detalhes: [Homebrew](../packaging/homebrew/README.md), [Scoop](../packaging/scoop/README.md).

**Opções do script.** Sem argumentos, os scripts instalam a release mais recente. Para fixar uma versão, passe-a como argumento: `install.sh 0.10.2` ou `install.ps1 -Version 0.10.2`. Esses números de versão são só um exemplo; escolha uma das [releases](https://github.com/pedrosatin/ttv-tui/releases). Veja o plano com `--dry-run` ou mude o destino com `--prefix`. No Windows, `install.ps1 -DryRun` mostra o plano.

**Atalho de desktop.** O `install.sh` instala o atalho e o ícone só a partir do tarball da release, depois de conferir o SHA-256. Se faltar um deles, como nas releases até a v0.1.7, ele avisa e não instala nenhum. O PKGBUILD também instala os dois. Depois de `go install` ou `go build`, copie os dois:

```bash
install -Dm644 packaging/ttv-tui.desktop ~/.local/share/applications/ttv-tui.desktop
install -Dm644 assets/ttv-tui.svg ~/.local/share/icons/hicolor/scalable/apps/ttv-tui.svg
```

</details>

<details>
<summary>O que o script de instalação confere</summary>

O script instala a release mais recente em `~/.local/bin`. Ele confere o SHA-256 e, quando o `gh` está no `PATH`, a attestation de proveniência do GitHub, e avisa quando o `gh` não está instalado. Com o `gh` presente, ele precisa estar autenticado (`gh auth login`); sem login, o instalador para sem instalar.

</details>

> [!WARNING]
> Só o Linux amd64 foi testado à mão. No macOS e no Windows o código compila e os testes automáticos passam, mas ninguém conferiu vídeo, áudio, login, área de transferência ou encerramento numa máquina real. Relatos são bem-vindos nas [issues](https://github.com/pedrosatin/ttv-tui/issues).

<details>
<summary>Quais sistemas têm build e quais foram testados</summary>

| Sistema | Build da release | Testes no CI | Testado à mão |
| --- | --- | --- | --- |
| Linux amd64 | Sim | Sim | Sim, no Arch Linux com Wayland |
| Linux arm64 | Sim | Não | Não |
| macOS arm64 (Apple Silicon) | Sim | Sim | Não |
| Windows x64 | Sim | Sim | Não |
| macOS Intel, Windows ARM | Sim, experimental | Não | Não |

Os comandos de dependência do macOS, do Windows e do Debian/Ubuntu também não foram rodados à mão.

A tela dividida precisa de 80 colunas. Abaixo disso, o app mostra só o chat ou só a lista.

</details>

## Uso

```bash
ttv-tui                     # navegar e assistir, sem conta
ttv-tui doctor              # confere dependências, caminhos e se há token
ttv-tui login --import twt  # opcional: usa o token do twitch-tui para enviar mensagens
```

Escolha uma categoria com `Enter` e depois um canal com `Enter`. A live começa e o chat abre à direita. Para tocar uma URL da Twitch, da Kick ou do YouTube, aperte `Ctrl+F` e cole o endereço.

| Tecla | Ação |
| --- | --- |
| `Enter` | Abre a categoria ou assiste ao canal |
| `Space` | Abre a prévia do canal destacado |
| `/` e `Ctrl+F` | Filtra a lista, e busca na plataforma ou cola uma URL |
| `p` | Troca a lista entre Twitch e Kick |
| `f` | Favorita um canal ou fixa uma categoria |
| `Tab` e depois `i` | Vai ao chat e escreve uma mensagem |
| `Q` | Escolhe a qualidade do vídeo |
| `?` | Mostra todos os atalhos |
| `Ctrl+Q` | Sai |

O envio de mensagens funciona só na Twitch e precisa de um token. Antes de usar o `login --from-browser`, leia [o que ele alcança](#conta-e-chat), pois ele copia um cookie que é uma sessão completa da sua conta na Twitch e o guarda em texto puro.

## Todos os atalhos

<details>
<summary>Lista e busca</summary>

| Tecla | Ação |
| --- | --- |
| `↑` `↓` ou `j` `k` | Move a seleção |
| `PgUp` `PgDn` | Move uma tela |
| `Home` / `g g`, `End` / `G` | Primeiro ou último item carregado |
| `Enter` | Abre a categoria ou assiste ao canal |
| `f` | Favorita um canal ou fixa uma categoria; aperte de novo para remover |
| `x` | Tira o canal destacado dos recentes |
| `X` | Limpa todos os recentes da lista; `y` confirma, `Esc` ou `n` os mantém |
| `/` | Filtra a lista atual; `Enter` abre o item destacado e `Ctrl+F` busca com o texto |
| `Ctrl+F` | Busca canais e categorias na plataforma que a lista mostra, ou cola a URL de uma live |
| `Ctrl+K` | Abre o seletor rápido para ir a um favorito, recente, categoria carregada ou ação |
| `p` | Troca a lista entre Twitch e Kick; o vídeo e o chat continuam |
| `L` | Filtra canais por idioma e público |
| `r` | Tenta de novo carregar a lista ou o vídeo |
| `Esc` | Limpa o filtro ou volta às categorias |
| `g c` / `Ctrl+R` | Vai ao topo das categorias ao vivo de qualquer lugar, passando das fixadas, dos favoritos e dos recentes |
| `g f` / `g r` | Vai aos favoritos / aos recentes |
| `Tab` | Alterna o foco entre a lista e o chat |

</details>

<details>
<summary>Chat</summary>

| Tecla | Ação |
| --- | --- |
| `i` | Escreve uma mensagem |
| `Enter` | Envia a mensagem |
| `Esc` | Sai da escrita e guarda o rascunho |
| `Ctrl+W` ou `Alt+Backspace` | Apaga a palavra anterior na mensagem, na busca e no filtro |
| `↑` `↓` `PgUp` `PgDn` `Home` `g g` | Rola o histórico |
| `End` ou `G` | Volta às mensagens ao vivo |
| `y` | Copia a mensagem selecionada |
| `Ctrl+T` | Reconecta ao chat |

</details>

<details>
<summary>Vídeo, layout e app</summary>

| Tecla | Ação |
| --- | --- |
| `Space` | Prévia do canal destacado com o foco na lista; pausa ou retoma com o foco no chat |
| `+` `-` | Sobe ou desce o volume em 5% |
| `m` | Liga ou desliga o mudo; a barra de status mostra `mudo` no lugar do volume |
| `Q` | Escolhe a qualidade do vídeo que está tocando; só o vídeo reinicia |
| `Ctrl+X` | Para o vídeo sem sair do app |
| `Ctrl+W w` | Troca o layout: dividido (lista + chat), chat, lista, foco (nenhum painel) |
| `Ctrl+W h` / `Ctrl+W l` | Mostra ou esconde o painel da esquerda / da direita: a lista e o chat, até `Ctrl+W x` trocar os lados |
| `?` ou `F1` | Mostra ou esconde a ajuda de atalhos. Ela abre na seção do que você está usando; `Tab` / `→` e `Shift+Tab` / `←` passam de uma seção a outra |
| `Ctrl+Q` | Sai |

Com o foco na mensagem, na busca ou no filtro, o que se digita fica no campo: `Space`, `=` e `_` entram como texto, `Ctrl+W` apaga a palavra e `Ctrl+H` não faz nada. Fora do campo, Ctrl+W inicia o prefixo de janela; Ctrl+H fica livre.

`Space`, `+` `-` e `m` funcionam também na janela do `mpv`. As outras teclas dela não fazem nada.

</details>

<details>
<summary>Só na janela única</summary>

| Tecla | Ação |
| --- | --- |
| `Ctrl+→` / `Ctrl+←` | Alarga / estreita a lista |
| `Alt+←` / `Alt+→` ou `Ctrl+W <` / `Ctrl+W >` | Alarga / estreita o chat |
| `Ctrl+W o` ou `Ctrl+O` | Põe o chat ao lado do vídeo ou sobre ele |
| `Alt+↑` / `Alt+↓` ou `Ctrl+W +` / `Ctrl+W -` | Aumenta / diminui a altura do chat sobreposto |
| `Alt+PgUp` / `Alt+PgDn` | Aumenta / diminui a opacidade do chat sobre o vídeo |
| `Ctrl+W x` | Troca os lados da lista e do chat |
| `Ctrl+B` | Mostra ou esconde a lista; no terminal, o Ctrl+B fica para o tmux |

O app guarda essas escolhas no `config.toml`.

</details>

<details>
<summary>Prefixo de janela e teclas próprias</summary>

Ctrl+W é um prefixo: h/l alternam o painel da esquerda/direita, o sobrepõe o chat, x troca os lados, w cicla o layout, +/- ajustam a altura e </> a largura do chat. O popup aparece após uma pausa curta; a sequência funciona na hora. Esc cancela. Ctrl+B também alterna a lista na janela; no terminal, fica para o tmux. Use g f para favoritos, g r para recentes e g g para o topo. Configs existentes recebem um aviso único. Ctrl+O continua pondo o chat sobre o vídeo, ao lado de Ctrl+W o. Defina `keymap = "classic"` no config para restaurar as teclas anteriores, incluindo Ctrl+H/L/P, Ctrl+W para ciclar, l minúsculo, g (Home) e Ctrl+S para buscar.

A seção `[keys]` troca teclas individuais sobre essa base. As chaves são os nomes curtos das ações (`toggle_list`, `search`, …) e o config também aceita a forma longa `action.*`. Os valores usam os nomes de tecla do bubbletea (`ctrl+b`, `f1`, `g c`), e a lista vazia desliga a ação. A ajuda, o rodapé e os avisos de início mostram as teclas efetivas, e o `ttv-tui doctor` imprime o mapa completo com os avisos de validação.

```toml
keymap = "default"

[keys]
toggle_list = ["ctrl+b"]
search = ["ctrl+f", "f2"]
help = []
```

</details>

## Assistir

<details>
<summary>Dá para assistir Kick?</summary>

Dá. Aperte `p` e a lista mostra as categorias ao vivo da Kick, das mais assistidas para as menos. O `Enter` abre uma categoria e lista os canais dela com espectadores e título, o `/` filtra o que está carregado e o `Ctrl+F` busca canais e categorias da Kick pelo nome. O resultado da busca só diz se o canal está ao vivo; título e espectadores aparecem quando você o abre. O canal que esconde a contagem de espectadores na Kick mostra `[vivo]` no lugar do número. O `p` de novo volta para a Twitch.

A URL também serve: aperte `Ctrl+F` e cole `https://kick.com/<canal>`. Todo canal aberto entra nos recentes, onde o `f` o põe nos favoritos, e a lista mostra se ele está ao vivo, com título e espectadores.

O chat abre ao lado do vídeo e é só leitura. Enviar exige conta na Kick e um app registrado, que este projeto não usa. Emotes aparecem pelo nome, e a mensagem que um moderador apaga continua na tela.

A Kick não tem API pública para nada disso sem conta. O app lê o JSON que o próprio site usa e a conexão de chat que o player do site abre, então os dois podem parar de funcionar quando a Kick mudar algo:

- `Catálogo da Kick indisponível agora`: a barreira na frente do site (Cloudflare) recusou o app. Os favoritos e os recentes continuam na tela e ainda abrem. Aperte `r` para tentar mais tarde ou `p` para voltar à Twitch.
- `Kick recusou o pedido (HTTP 403)`: a barreira na frente do site bloqueou o app. Espere um pouco e aperte `Ctrl+T` para tentar o chat de novo.
- `Kick recusou a chave do chat`: a Kick trocou a chave do serviço de chat (Pusher). Abra um canal da Kick no navegador, ache na aba de rede o WebSocket para `ws-us2.pusher.com/app/<chave>` e ponha essa chave no `config.toml`:

  ```toml
  kick_pusher_key = "<chave>"
  ```

- `Erro: Kick sem navegador`: a Kick respondeu 403, e o streamlink precisa de um navegador baseado no Chromium para passar pela checagem. Ele procura no `PATH` `chromium`, `chromium-browser`, `chrome`, `google-chrome` e `google-chrome-stable`. No macOS, tenta também o Chromium e o Google Chrome em `/Applications` e `~/Applications`; no Windows, o Edge e o Chrome onde os instaladores deles os põem. Instale um deles ou ponha no `config.toml` o caminho de outro navegador baseado no Chromium:

  ```toml
  kick_browser = "/usr/bin/brave"
  ```

  Um caminho relativo vale a partir do diretório em que você abre o app. O navegador só vai para o streamlink quando um canal da Kick toca. O `ttv-tui doctor` informa os navegadores compatíveis que encontra nas entradas absolutas do `PATH` e nos diretórios padrão de instalação.

- O chat da Kick conecta direto no Pusher e ignora o `HTTPS_PROXY`. Atrás de um proxy obrigatório, a lista ainda mostra o estado do canal, mas o chat fica reconectando.

</details>

<details>
<summary>Dá para assistir YouTube?</summary>

Dá, por URL ou `@canal`, sem catálogo para navegar. Aperte `Ctrl+F`, ou `/`, e cole um link de live, como `youtube.com/watch?v=...`, `youtu.be/...`, `youtube.com/live/...` ou `youtube.com/@canal/live`, que abre na hora. Digitar `@canal` busca na Twitch ou na Kick, a que a lista mostrar, e os resultados terminam com a linha "Abrir @canal no YouTube"; `Enter` nela abre o canal, e a linha fica mesmo quando a plataforma não acha nada. O app confere se a transmissão está ao vivo, entrega `@canal` ao `streamlink` como `/@canal/live` e abre o chat ao vivo ao lado do vídeo sem exigir conta.

O chat do YouTube é só leitura e consulta o innertube no intervalo que a própria resposta pede, com espera crescente em caso de erro. A barra de status nunca mostra intervalo comercial no YouTube porque o plugin do YouTube no `streamlink` não emite sinal verificável de anúncio.

Canais salvos do YouTube aparecem nos favoritos e recentes com a marca `[YouTube]` e conferem o estado ao vivo ao abrir o app. Vídeos sob demanda, canais sem live ativa, transmissões que exigem login (por idade, para membros ou privadas) e bloqueios com `"Sign in to confirm you're not a bot"` mostram mensagem própria na barra ou no chat.

</details>

<details>
<summary>Bloqueia anúncio?</summary>

Na Twitch, o `streamlink` descarta os trechos de anúncio da transmissão. Durante o intervalo, a barra de status mostra `Intervalo comercial: o vídeo volta sozinho` com uma contagem regressiva.

Na Kick, o anúncio hoje passa no player do site, fora do vídeo, e a live chega ao app sem ele. O Amazon IVS, que entrega o vídeo da Kick, sabe costurar o anúncio no vídeo. Se a Kick ligar isso, o app entrega ao `streamlink` uma cópia própria do plugin da Kick, que descarta os trechos marcados como anúncio, e a barra de status mostra o intervalo como na Twitch. Se uma atualização do `streamlink` mudar o que essa cópia usa por dentro, o vídeo toca pelo plugin original da Kick, com anúncio, e o motivo aparece no terminal quando você sai do app. Veja o [ADR 0019](adr/0019-kick-filtro-de-anuncio.md).

</details>

<details>
<summary>Como troco a qualidade do vídeo?</summary>

Aperte `Q` com um vídeo tocando. O menu lista as qualidades que a live oferece, da maior para a menor, com a atual marcada. O `Enter` reinicia só o vídeo na qualidade escolhida; o chat e o volume ficam como estão. A escolha vale só para essa live: o próximo canal abre no padrão.

O padrão é `best`. Para mudar, defina `quality` no `config.toml` com o nome de uma qualidade ou com uma lista que o `streamlink` tenta em ordem:

```toml
quality = "720p60,720p,best"
```

A prévia ao vivo sempre abre na menor qualidade.

</details>

<details>
<summary>Por que o vídeo abre em outra janela?</summary>

O app não decodifica vídeo. O `mpv` toca numa janela própria, e o app o controla por IPC. A janela do `mpv` não tem controles. Use as teclas do app e feche o vídeo com `Ctrl+X` ou fechando a janela.

Quando o `ttv-tui-window` está ao lado do `ttv-tui` e consegue abrir uma janela, o app abre uma janela única, com a lista, o vídeo e o chat lado a lado. Ela precisa do SDL3 e do libmpv. No Linux amd64, o script de instalação já instala o `ttv-tui-window`; ele foi testado à mão no Wayland, não no X11. No Windows x64, o `install.ps1` o instala numa pasta `ttv-tui-window`, com as DLLs; uma prova de conceito funcionou no Windows 11. No macOS ele é compilado a partir do código, e ninguém o testou lá. Para ficar no terminal, rode `ttv-tui --terminal`. Por enquanto, emoji colorido aparece como quadrado vazio nessa janela. Veja os ADRs [0011](adr/0011-janela-unica.md) e [0012](adr/0012-janela-unica-multiplataforma.md).

O chat sobreposto usa a altura toda, com mensagens junto da entrada. O app guarda a altura
em `chat_overlay_rows`, uma porcentagem de 1 a 100, com mínimo de seis linhas na tela.
Para fundo só atrás do texto, use `chat_overlay_backdrop = "text"` no config.

</details>

<details>
<summary>Como funcionam os favoritos e os canais recentes?</summary>

Aperte `f` num canal para pô-lo nos favoritos ou numa categoria para fixá-la. Aperte de novo para remover. As categorias fixadas aparecem no topo da tela inicial da própria plataforma. Enter abre os canais dela. A audiência vem do catálogo carregado; sem contagem atual, a categoria mostra `[não verificado]`. Na busca, categorias fixadas aparecem com ★. Todo canal que você abre entra nos recentes, que guardam os últimos 50. A tela inicial mostra os favoritos, os 6 recentes mais novos e uma linha `mais…` que abre o resto. Com a lista aberta, a linha `menos…` no fim dela volta aos 6 primeiros. O `x` num recente o tira da lista, e ele não volta quando você reabre o app. O `X` limpa todos os recentes que a lista mostra depois que você responde `y`. Na lista inicial, isso inclui os do YouTube, que não tem catálogo próprio; os da outra plataforma com catálogo ficam. Numa categoria ou numa busca, os resultados vêm primeiro, e um favorito fica no lugar dele, marcado com ★.

Numa sessão nova, esses canais aparecem com `[não verificado]` até você abri-los ou eles surgirem numa lista ao vivo. Eles ficam no `state.json`, não na sua conta da Twitch.

</details>

<details>
<summary>Mostra emotes, VODs ou os canais que eu sigo?</summary>

Ainda não:

- Emotes aparecem como texto. As imagens da Twitch, do BTTV e do 7TV não são desenhadas.
- Só lives tocam. VODs e clipes, não.
- Favoritos e canais recentes não sincronizam com os canais que você segue na Twitch.

</details>

## Conta e chat

<details>
<summary>Preciso de conta na Twitch?</summary>

Não. Navegar, assistir e ler o chat funcionam sem login. O token só serve para enviar mensagens.

</details>

<details>
<summary>Como faço login para enviar mensagens?</summary>

Escolha um:

- `ttv-tui login --import twt` copia o token do [twitch-tui](https://github.com/Xithrius/twitch-tui). É um token restrito ao chat, por isso é o preferido.
- `ttv-tui login --from-browser` copia o cookie `auth-token` do Brave, Chrome, Chromium, Edge, Vivaldi, Opera ou Firefox. Passe `--browser` e `--profile` para pular a pergunta. Por enquanto funciona só no Linux e precisa do `sqlite3`. Navegadores da família Chromium também precisam do `secret-tool`, do pacote `libsecret`.

</details>

<details>
<summary>O <code>--from-browser</code> é seguro?</summary>

Saiba o que ele alcança antes de usar:

- O cookie `auth-token` é uma sessão completa da sua conta na Twitch, não um token só de chat.
- Para decifrá-lo nos navegadores da família Chromium, o app lê a chave do navegador no chaveiro do sistema. Essa chave decifra todos os cookies daquele navegador. O app lê só a linha da Twitch e descarta a chave quando o `login` termina.
- O token fica em texto puro no `config.toml`, com permissão `0600` no Linux e no macOS. O app nunca o imprime.

Os detalhes estão no [SECURITY.md](../SECURITY.md).

</details>

<details>
<summary>Como saio da conta ou revogo o token?</summary>

Apagar o arquivo local não encerra a sessão na Twitch. Faça as duas coisas:

1. Na twitch.tv, abra **Configurações → Segurança e privacidade → Sair em todos os lugares**. Para um token importado do `twt`, você também pode revogá-lo em **Configurações → Conexões**.
2. Apague o `config.toml`. O `ttv-tui doctor` mostra onde ele está. No Linux:

   ```bash
   rm -f "${XDG_CONFIG_HOME:-$HOME/.config}/ttv-tui/config.toml"
   ```

</details>

<details>
<summary>O que significam <code>[enviando]</code>, <code>[recusada]</code> e as outras marcas do chat?</summary>

| Marca | Significado |
| --- | --- |
| `[enviando]` / `[confirmada]` | Esperando o servidor / o servidor confirmou a mensagem |
| `[recusada: <motivo>]` | Não foi enviada. O motivo pode ser modo lento, só seguidores, só inscritos, só emotes, mensagem repetida, banimento ou falta de resposta do servidor |
| `[descartada: …]` | A mensagem bateu no limite da Twitch, de 20 mensagens a cada 30 segundos, ou você trocou de canal antes do envio |
| `[novo]` | Mensagem de uma conta nova |
| `[apagada]` | Um moderador apagou a mensagem. Você ainda pode ler e copiar o texto |

Mensagens com menos de 1 segundo de intervalo esperam numa fila. Comandos com barra são bloqueados, exceto `/me`, e o rascunho fica.

</details>

<details>
<summary>Dá para banir, silenciar ou apagar mensagens?</summary>

Não. A Twitch tirou os comandos de moderação do IRC, e um `/ban` sairia como mensagem pública. Moderação exige a API Helix e um app registrado na Twitch, que este projeto não usa.

</details>

<details>
<summary>Para onde o <code>y</code> copia?</summary>

Dentro do tmux, o app tenta primeiro o buffer do tmux. Depois tenta `wl-copy`, `xclip` e OSC 52, nessa ordem. A barra de status diz qual funcionou. Dentro do tmux, o OSC 52 precisa de `set-clipboard on`. A cópia leva o canal e o horário, por exemplo `canal #login · 2026-11-10 14:30 · nick: texto`.

</details>

## Instalação e problemas comuns

<details>
<summary>Como instalo as dependências?</summary>

`streamlink` e `mpv` são obrigatórios para o vídeo. `sqlite3` e `secret-tool` só importam para o `login --from-browser`.

| Sistema | Comando |
| --- | --- |
| Arch Linux | `sudo pacman -S streamlink mpv sqlite libsecret` |
| Debian / Ubuntu | `sudo apt install streamlink mpv sqlite3 libsecret-tools` |
| macOS | `brew install mpv streamlink` |
| Windows (winget) | `winget install --id shinchiro.mpv -e` e `winget install --id streamlink.streamlink -e` |
| Windows (Scoop) | `scoop bucket add extras` e `scoop install extras/mpv extras/streamlink` |

Só o comando do Arch foi testado. Se a sua distribuição traz um `streamlink` antigo, instale um atual com `pipx install streamlink`.

A janela única no Linux também precisa do SDL3 e do libmpv. No Arch, é `sudo pacman -S sdl3 mpv`.

Depois, rode `ttv-tui doctor`. Ele lista o que falta.

</details>

<details>
<summary>O vídeo não toca ou não tem som</summary>

1. Rode `ttv-tui doctor`. Ele aponta `streamlink` ou `mpv` ausentes, o navegador de que a Kick pode precisar, os caminhos em uso e se há token, sem mostrá-lo.
2. `Erro: Canal offline` quer dizer que a live acabou. Escolha outro canal ou aperte `r` para tentar de novo.
3. Confira se a barra de status não mostra `vol 0` nem `mudo`. Aperte `+` para subir o volume e `m` para tirar o mudo.
4. No Linux, confira se `WAYLAND_DISPLAY` ou `DISPLAY` está definido e se há um servidor de áudio rodando.
5. Depois de uma falha, aperte `?` para ler o último erro do `streamlink` ou do `mpv`.

</details>

<details>
<summary>O app pede para encerrar "um player de uma sessão anterior"</summary>

Uma execução anterior foi morta antes de fechar o `streamlink` e o `mpv`. Responda `S` para encerrar o player que sobrou.

</details>

<details>
<summary>Para onde foi o chat?</summary>

O terminal tem menos de 80 colunas, e a tela dividida esconde o chat. Aperte `Ctrl+W l` para ver o chat na largura toda ou alargue o terminal.

</details>

<details>
<summary>Onde o app guarda os arquivos?</summary>

| Sistema | Config e token | Favoritos e recentes |
| --- | --- | --- |
| Linux | `~/.config/ttv-tui/config.toml` | `~/.local/state/ttv-tui/state.json` |
| macOS | `~/Library/Application Support/ttv-tui/config.toml` | `~/Library/Application Support/ttv-tui/state/state.json` |
| Windows | `%APPDATA%\ttv-tui\config.toml` | `%LOCALAPPDATA%\ttv-tui\state.json` |

`XDG_CONFIG_HOME` e `XDG_STATE_HOME` substituem esses caminhos em qualquer sistema. Se o `state.json` corromper, o app o salva como `state.json.bak` e começa com as listas vazias.

</details>

<details>
<summary>Como mudo o idioma ou desligo as cores?</summary>

Passe `--lang en` ou `--lang pt-BR`, ou defina `language` no `config.toml`. Sem nenhum dos dois, o app segue o seu `LANG` e, na falta dele, usa inglês.

Para desligar as cores, rode com `NO_COLOR=1`. Os símbolos `▸ ★ ● ▶ ‖ ✖` continuam mostrando o estado.

</details>

<details>
<summary>Por que <code>Ctrl+C</code> não sai? <code>Ctrl+S</code> não trava o terminal?</summary>

Saia com `Ctrl+Q`, que funciona até durante a digitação. `Ctrl+C` só mostra o aviso `Para sair use Ctrl+Q`.

O modo raw desliga XON/XOFF, então Ctrl+Q chega à ação de sair. Ctrl+S fica livre no mapa padrão; o classic mantém o alias de busca.

</details>

## Desenvolvimento

<details>
<summary>Como funciona?</summary>

O app junta três ferramentas e desenha a interface em volta delas:

1. **Listas.** Categorias, canais e busca vêm da API GraphQL pública que a própria twitch.tv usa. O app não registra aplicativo na Twitch.
2. **Vídeo.** Quando você abre um canal, o app inicia o `streamlink`. Ele busca a live na melhor qualidade (ou na definida no `config.toml`), descarta os trechos de anúncio e repassa o vídeo ao `mpv`. O app manda pausa, volume, mudo e parada ao `mpv` por um socket IPC JSON local.
3. **Chat.** O chat se conecta ao IRC da Twitch por TLS. Sem token, entra como anônimo e só lê.

O app toca um canal por vez. Abrir outro canal encerra o player anterior e leva o chat para a nova sala. Cada canal guarda o próprio rascunho de mensagem até você sair do app; a troca nunca o envia, e voltar ao canal traz o rascunho de volta. `Ctrl+X` para só o vídeo, e o chat continua aberto. `Ctrl+Q` encerra o `streamlink` e o `mpv`, apaga os arquivos temporários de IPC e desconecta o chat.

Os [ADRs](adr/) explicam cada escolha.

</details>

<details>
<summary>Build, testes e lint</summary>

São as mesmas verificações do CI:

```bash
TMPDIR=/tmp go build ./...
TMPDIR=/tmp go vet ./...
TMPDIR=/tmp go test -count=1 ./...
TMPDIR=/tmp go test -race -count=1 ./internal/player ./internal/chat ./internal/ui ./internal/store
TMPDIR=/tmp go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run
```

O `TMPDIR=/tmp` mantém os caminhos dos sockets de teste abaixo do limite de 108 bytes do Unix.

Os cenários de UX (teclas na entrada, a tela inteira comparada com um golden) estão descritos em [`cenarios-de-ux.md`](cenarios-de-ux.md).

As decisões de desenho estão em [`docs/adr/`](adr/).

</details>

## Licença

MIT. Veja [LICENSE](../LICENSE).
