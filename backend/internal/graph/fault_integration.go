//go:build integration

package graph

func (g *Graph) FailNextVersionWriteForTest(err error) {
	g.versionWriteFault.Store(&err)
}
