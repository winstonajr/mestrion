Output docs/media/demo-backup.gif
Set FontSize 14
Set Width 1200
Set Height 640
Set Theme "Catppuccin Mocha"
Set LoopOffset 30%
Set TypingSpeed 10ms

Type "msn bk -o $HOME/mestrion-demo.tar.gz --force"
Enter
Sleep 2s
Type "msn rs --dry-run --dest $HOME/restore-target $HOME/mestrion-demo.tar.gz"
Enter
Sleep 2s
