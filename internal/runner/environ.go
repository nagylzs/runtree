package runner

import (
	"os"
	"slices"
	"strings"
	"sync"
)

var (
	hiddenEnvLock sync.Mutex
	hiddenEnv     = map[string]bool{}
	setEnv        = map[string]string{}
)

// HideEnv keeps an environment variable of this process from the processes that the local runner starts: one that
// runtree sets for itself (e.g. the GTK renderer of the GUI), not for the commands of the nodes. rtrunner is a
// process of its own, it is not affected.
func HideEnv(name string) {
	hiddenEnvLock.Lock()
	defer hiddenEnvLock.Unlock()
	hiddenEnv[name] = true
}

// SetEnv sets an environment variable of the processes that the local runner starts, instead of the one of this process
// (e.g. TERM: their terminal is the one of runtree, not the one that runtree runs in). The envs of the nodes override it.
func SetEnv(name, value string) {
	hiddenEnvLock.Lock()
	defer hiddenEnvLock.Unlock()
	setEnv[name] = value
}

// environ is the environment of this process without the hidden variables, and with the ones that are set for the
// processes (see HideEnv, SetEnv)
func environ() []string {
	hiddenEnvLock.Lock()
	defer hiddenEnvLock.Unlock()
	env := os.Environ()
	if len(hiddenEnv) == 0 && len(setEnv) == 0 {
		return env
	}
	env = slices.DeleteFunc(env, func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		_, set := setEnv[name]
		return set || hiddenEnv[name]
	})
	for name, value := range setEnv {
		env = append(env, name+"="+value)
	}
	return env
}
