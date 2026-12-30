package browser

type ModifierKeySession interface {
	KeyDownCancelledWithCode(key, code string, shift, ctrl, alt, meta bool) bool
	HasKeyDown(key string) bool
	KeyUpWithCode(key, code string, shift, ctrl, alt, meta bool) bool
}

func ExecutePressModifierKey(session ModifierKeySession, key, code string, shift, ctrl, alt, meta bool) bool {
	session.KeyDownCancelledWithCode(key, code, shift, ctrl, alt, meta)
	return true
}

func ExecuteReleaseModifierKey(session ModifierKeySession, key, code string, shift, ctrl, alt, meta bool) bool {
	if !session.HasKeyDown(code) {
		return false
	}
	session.KeyUpWithCode(key, code, shift, ctrl, alt, meta)
	return true
}
