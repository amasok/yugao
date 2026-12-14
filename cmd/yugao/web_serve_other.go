//go:build !unix

package main

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/amasok/yugao/internal/env"
)

// Windows has no socket of the cross-repo web (design-open.md 2.1): nothing is started.

var errNoServe = errors.New("Windows では使えません。yugao web --print-url を使ってください")

func startWebProcess(context.Context, env.Env) (string, error) { return "", errNoServe }

func readyWriter(env.Env) io.WriteCloser { return nil }

func openWebLog(string) (*os.File, error) { return nil, errNoServe }
