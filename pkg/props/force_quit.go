package props

import "sync"

// ForceQuit holds what must run before a second signal ends the process at
// once, so a command can stop work the exit would leave behind, such as a
// child in its own process group (go-tool-base spec 0223 D39). The zero value
// is ready to use, and a nil *ForceQuit registers and runs nothing.
type ForceQuit struct {
	mu    sync.Mutex
	next  int
	hooks map[int]func()
}

// Add registers fn and returns the function that removes it. fn runs on the
// way out of the process, so it must return quickly.
func (f *ForceQuit) Add(fn func()) (remove func()) {
	if f == nil {
		return func() {}
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.hooks == nil {
		f.hooks = map[int]func(){}
	}

	id := f.next
	f.next++
	f.hooks[id] = fn

	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()

		delete(f.hooks, id)
	}
}

// Run calls every registered hook.
func (f *ForceQuit) Run() {
	if f == nil {
		return
	}

	f.mu.Lock()
	hooks := make([]func(), 0, len(f.hooks))

	for _, fn := range f.hooks {
		hooks = append(hooks, fn)
	}
	f.mu.Unlock()

	for _, fn := range hooks {
		fn()
	}
}
