//go:build !windows

package editor

import "strings"

func editorArguments(editor string) ([]string, error) { return strings.Fields(editor), nil }
