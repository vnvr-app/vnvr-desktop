package app

// ForgetVideoLock lets a test look at a device again at once.
func (a *App) ForgetVideoLock(id string) { a.locks.forget(id) }
