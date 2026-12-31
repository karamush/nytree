//go:build windows

package sleeplock

// На Windows блокировка засыпания экрана не реализована.
func acquireSystemd() (func(), bool) { return nil, false }
func acquireXset() (func(), bool)    { return nil, false }
