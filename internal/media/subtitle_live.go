//go:build windows

package media

func (l *Live) subtitleSource() subtitleLocation {
	if l == nil {
		return subtitleLocation{}
	}
	return l.subtitleInput
}
