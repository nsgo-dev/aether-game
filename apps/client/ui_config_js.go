//go:build js

package main

// The browser has no user config directory, so the UI config lives in the same localStorage-backed core.Storage as the account settings and saves.
func (a *clientApp) loadUIConfigRaw() ([]byte, bool) {
	if a.acct == nil {
		return nil, false
	}
	return loadUIConfigKV(a.acct.storage)
}

func (a *clientApp) storeUIConfigRaw(data []byte) {
	if a.acct == nil {
		return
	}
	storeUIConfigKV(a.acct.storage, data)
}
