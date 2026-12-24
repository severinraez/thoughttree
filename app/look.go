package app

// Looks returns the IDs of the idea's memos that the user marked as "have a
// look".
func (a *App) Looks(ideaID string) ([]string, error) { return a.st.Looks(ideaID) }

// MarkLook sets or removes a memo's mark "have a look". Only the user does so,
// except that archiving the memo removes it.
func (a *App) MarkLook(ideaID, memoID string, on bool) error {
	changed, err := a.st.SetLook(ideaID, memoID, on)
	if err != nil {
		return err
	}
	if changed {
		a.events.publish(ideaID)
	}
	return nil
}
