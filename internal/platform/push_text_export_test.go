package platform

// PushText and WordingOf let the outside tests check what a push says of
// each kind of update.
var PushText = pushText

func WordingOf(w Wording) Wording {
	p := &Platform{cfg: Config{Wording: func(string) Wording { return w }}}
	return p.wording("")
}
