//go:build !unix

package main

import (
	"context"
	"io"
	"os"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
)

// Windows has no socket of the cross-repo web (design-open.md 2.1): nothing is started.

var errNoServe = i18n.Errorf(tWebUnsupported)

func startWebProcess(context.Context, env.Env) (string, error) { return "", errNoServe }

func readyWriter(env.Env) io.WriteCloser { return nil }

func openWebLog(string) (*os.File, error) { return nil, errNoServe }
