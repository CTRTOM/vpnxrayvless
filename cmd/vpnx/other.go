//go:build !android && !linux

package main

import "errors"

func androidRun([]string) error { return errors.New("only on Android") }
