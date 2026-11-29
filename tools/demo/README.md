# Demo do README

Grava `docs/img/demo.gif` e `docs/img/demo.png` (e as versões `.pt-BR`) com o
[vhs](https://github.com/charmbracelet/vhs): o app do checkout num terminal, com uma live
pública da Twitch, leitura anônima e o fluxo catálogo → categoria → canal → chat.

```sh
tools/demo/record.sh          # en e pt-BR
tools/demo/record.sh pt-BR    # só um idioma
```

Leva cerca de 40 segundos por idioma, depois de compilar.

## O que a gravação mostra

- `demo.gif`: 14 s, 960×600. Categorias ao vivo, filtro `/League`, lista de canais, `Enter`
  no canal mais assistido e `Tab` para o chat. O vídeo não aparece no GIF: no terminal ele
  toca numa janela própria do `mpv`, e a barra de status diz isso.
- `demo.png`: o último quadro do GIF com um quadro da janela do `mpv` por cima, capturado
  pelo IPC do player durante a mesma gravação. A barra de título dessa janela traz o título
  real do `mpv`; a moldura é desenhada pelo script.

## Privacidade

O `record.sh` aponta `XDG_CONFIG_HOME`, `XDG_STATE_HOME`, `XDG_CACHE_HOME` e `XDG_DATA_HOME`
para um diretório novo em `~/.cache/scratch/ttv-demo/run` (ou `$DEMO_RUN`). O app roda sem
token, sem favoritos e sem recentes: só aparecem dados públicos da Twitch. Antes de versionar,
confira os quadros: a live, os títulos dos canais e o chat mudam a cada gravação.

## O que exige

- Go, `vhs`, `ttyd`, `ffmpeg`, ImageMagick (`magick`), `python3`, `streamlink` e `mpv`.
- Uma sessão gráfica: a janela do `mpv` abre de verdade por uns 15 s, com som.
- Rede até a Twitch e uma live no ar em League of Legends. O chat chega em rajadas; se a
  gravação terminar com o chat vazio, grave de novo.
