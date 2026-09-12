package main

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"golang.org/x/term"

	"termux-panel/internal/config"
)

// devDirEnv points the panel at a directory of frontend files instead of the
// embedded copy. Set it while iterating on the UI so a rebuild-and-upload cycle
// is not needed for every CSS tweak.
const devDirEnv = "PANEL_WEB_DIR"

// resolveStatic returns the frontend filesystem and a description of where it
// came from, for the startup log.
func resolveStatic(embedded embed.FS) (fs.FS, string, error) {
	if dir := os.Getenv(devDirEnv); dir != "" {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, "", fmt.Errorf("%s=%s: %w", devDirEnv, dir, err)
		}
		if !info.IsDir() {
			return nil, "", fmt.Errorf("%s=%s is not a directory", devDirEnv, dir)
		}
		return os.DirFS(dir), dir + " (" + devDirEnv + ")", nil
	}

	sub, err := fs.Sub(embedded, "web/dist")
	if err != nil {
		return nil, "", err
	}
	return sub, "embedded web/dist", nil
}

// promptAndSetPassword reads a password twice from the terminal with echo off,
// then stores its argon2id hash. Taking it from a flag would leak it into the
// process list and shell history.
func promptAndSetPassword(cfg *config.Config) error {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("stdin is not a terminal; run this from an interactive shell")
	}

	fmt.Print("New panel password: ")
	first, err := term.ReadPassword(fd)
	fmt.Println()
	if err != nil {
		return err
	}

	fmt.Print("Repeat password: ")
	second, err := term.ReadPassword(fd)
	fmt.Println()
	if err != nil {
		return err
	}

	pw := strings.TrimSpace(string(first))
	if pw != strings.TrimSpace(string(second)) {
		return errors.New("passwords do not match")
	}
	if len(pw) < 8 {
		return errors.New("password must be at least 8 characters")
	}
	return cfg.SetPassword(pw)
}
