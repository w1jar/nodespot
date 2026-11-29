//go:build !linux

package helper

import "errors"

func sa818DefaultProbe(string) error { return errors.New("the SA818 probe needs Linux") }
