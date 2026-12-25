//go:build darwin || windows

package app

import (
	"github.com/egoist/mygo/ui"
	"time"
)

const testFrame = 16 * time.Millisecond

func (a *app) component(fn func()) func() { return func() { mountView(&a.mainView, fn) } }

type testWindow struct {
	*ui.Tester
	Now func() time.Time
}

func clockedTester(view func(), w, h float32) *testWindow {
	t := &testWindow{}
	t.Tester = ui.NewTester(func() { t.Now = ui.Current().Now; view() }, w, h)
	return t
}
