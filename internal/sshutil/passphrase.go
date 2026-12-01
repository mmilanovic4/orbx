package sshutil

import (
	"fmt"
	"os"
	"runtime"

	"golang.org/x/term"
)

// PromptPassphrase asks for a passphrase on the terminal. It reads from
// /dev/tty instead of stdin, since stdin may be the piped key, and prints
// the prompt to stderr so stdout stays clean for piping.
func PromptPassphrase() ([]byte, error) {
	if runtime.GOOS == "windows" {
		return nil, fmt.Errorf("passphrase prompt is not supported on Windows, remove the passphrase from a copy of the key first (ssh-keygen -p)")
	}

	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("private key is encrypted and no terminal is available to ask for the passphrase")
	}
	defer tty.Close()

	fd := int(tty.Fd())
	if !term.IsTerminal(fd) {
		return nil, fmt.Errorf("private key is encrypted and no terminal is available to ask for the passphrase")
	}

	fmt.Fprint(os.Stderr, "Passphrase: ")
	pass, err := term.ReadPassword(fd)
	// ReadPassword does not echo the newline the user typed
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return nil, err
	}
	return pass, nil
}
