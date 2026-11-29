#!/usr/bin/env bash
# Grava a demo do README (docs/img/demo*.gif e demo*.png) com a fita demo.tape.
#
# Roda o app do checkout com config, estado e cache novos, sem token: nada do
# usuário que grava aparece na tela. O vídeo abre numa janela do mpv de verdade
# por cerca de 15 s; o PNG junta o último quadro do terminal com um quadro dessa
# janela, capturado pelo IPC do mpv durante a mesma gravação.
#
# Uso: tools/demo/record.sh [en|pt-BR ...]   (sem argumento, grava os dois)
set -euo pipefail

need() { command -v "$1" >/dev/null || { echo "falta $1 no PATH" >&2; exit 2; }; }
for tool in go vhs ttyd ffmpeg magick python3 streamlink mpv; do need "$tool"; done

repo=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
run=${DEMO_RUN:-$HOME/.cache/scratch/ttv-demo/run}
rm -rf "$run" && mkdir -p "$run/bin"
go build -C "$repo" -o "$run/bin/ttv-tui" ./cmd/ttv-tui

sockets=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/ttv-tui
font=$(fc-match -f '%{file}' 'JetBrains Mono' 2>/dev/null || true)

# grab espera o socket IPC de um player novo, dá tempo ao vídeo e salva um quadro
# e o título da mídia. Sockets que já existiam (outra instância aberta) ficam de fora.
cat > "$run/grab.py" <<'EOF'
import glob, json, os, socket, sys, time
root, out, delay = sys.argv[1], sys.argv[2], float(sys.argv[3])
before = set(glob.glob(os.path.join(root, "*", "*")))
deadline, sock = time.time() + 60, None
while sock is None and time.time() < deadline:
    for path in set(glob.glob(os.path.join(root, "*", "*"))) - before:
        try:
            s = socket.socket(socket.AF_UNIX)
            s.connect(path)
            sock = s
            break
        except OSError:
            pass
    time.sleep(0.3)
if sock is None:
    sys.exit("o player não abriu")
time.sleep(delay)
f = sock.makefile("rb")
def ask(cmd, rid):
    sock.sendall((json.dumps({"command": cmd, "request_id": rid}) + "\n").encode())
    while True:
        msg = json.loads(f.readline())
        if msg.get("request_id") == rid:
            return msg
title = ask(["get_property", "media-title"], 901).get("data") or "mpv"
ask(["screenshot-to-file", out, "video"], 902)
with open(out + ".title", "w") as t:
    t.write(f"{title} - mpv")
EOF

record() {
  local lang=$1 suffix=$2 dir="$run/$1"
  mkdir -p "$dir"
  cp "$repo/tools/demo/demo.tape" "$dir/"
  (
    cd "$dir"
    export XDG_CONFIG_HOME="$dir/config" XDG_STATE_HOME="$dir/state" XDG_CACHE_HOME="$dir/cache" XDG_DATA_HOME="$dir/data"
    export DEMO_BIN="$run/bin" DEMO_LANG="$lang"
    python3 "$run/grab.py" "$sockets" "$dir/mpv.jpg" 3 &
    grab=$!
    # Se o vhs falhar no meio, o grab e o mpv aberto pela gravação não ficam rodando.
    trap 'kill "$grab" 2>/dev/null || true; pkill -f -- "input-ipc-server=$sockets" 2>/dev/null || true' EXIT
    vhs demo.tape
    wait "$grab"
  )
  # O PNG parte do último quadro do GIF; o quadro do mpv é da mesma gravação, segundos antes.
  ffmpeg -v error -sseof -0.3 -i "$dir/demo.gif" -update 1 -frames:v 1 -y "$dir/terminal.png"
  # Janela do mpv por cima do canto inferior esquerdo da lista, com o título real.
  magick "$dir/mpv.jpg" -resize 400x225 \
    \( -size 400x26 xc:'#181825' -fill '#cdd6f4' ${font:+-font "$font"} -pointsize 13 -gravity west \
       -annotate +10+0 "$(cat "$dir/mpv.jpg.title")" \) +swap -append \
    -bordercolor '#45475a' -border 1 \
    \( +clone -background black -shadow 60x8+0+6 \) +swap -background none -layers merge +repage \
    "$dir/window.png"
  magick "$dir/terminal.png" "$dir/window.png" -geometry +28+258 -composite "$repo/docs/img/demo$suffix.png"
  cp "$dir/demo.gif" "$repo/docs/img/demo$suffix.gif"
}

langs=("$@")
[ ${#langs[@]} -gt 0 ] || langs=(en pt-BR)
for lang in "${langs[@]}"; do
  case $lang in
    en) record en "" ;;
    pt-BR) record pt-BR ".pt-BR" ;;
    *) echo "idioma desconhecido: $lang" >&2; exit 2 ;;
  esac
done
ls -la "$repo"/docs/img/demo*
