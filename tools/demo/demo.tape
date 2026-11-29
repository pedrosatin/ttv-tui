# Demo do README: catálogo → canal → chat, num terminal de verdade, com uma live
# pública no ar e leitura anônima (sem token). Rode pelo record.sh, que isola
# config, estado e cache e escolhe o idioma em DEMO_LANG.

Output demo.gif

Set Shell bash
Set Theme "Catppuccin Mocha"
Set FontSize 16
Set Width 960
Set Height 600
Set Padding 12
Set WindowBar Colorful
Set BorderRadius 10
Set Margin 0
Set TypingSpeed 120ms
Set Framerate 20

Hide
Type 'export PS1="$ " PATH="$DEMO_BIN:$PATH"; clear; ttv-tui -terminal -lang "$DEMO_LANG"'
Enter
Sleep 7.5s
Show

# As categorias ao vivo, ordenadas por espectadores.
Sleep 1s

# Filtra a lista e abre a categoria.
Type "/League"
Sleep 500ms
Enter
Sleep 2s

# Abre o canal mais assistido: o vídeo sai numa janela do mpv e o chat entra à direita.
Enter
Sleep 7.5s

# Foco no chat.
Tab
Sleep 2s

Hide
Ctrl+Q
Sleep 2s
