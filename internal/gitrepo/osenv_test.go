package gitrepo

import "github.com/amasok/yugao/internal/env"

// osEnv is the process's environment: the tests that set theirs with t.Setenv (and the
// testguard's) give git it, as before gitrepo took an Env (openspec/changes/test-env
// tasks.md 2.5). The tests of what is read from the Env give an env.Map instead.
var osEnv = env.OS()
