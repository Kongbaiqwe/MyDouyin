package app

func (a *app) hgFeedEnsure() {
	h := a.hg
	if h.top() != nil {
		return
	}
	a.hgStartFeed(hgFeedScopeChannel(a.hgFeedScope), true)
}
