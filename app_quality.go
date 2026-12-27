package main

func (a *App) CommunityQuality(room, share, hash string) (string, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return "", err
	}
	return c.QualitySnapshot(room, share, hash)
}
func (a *App) CommunityQualityAction(request string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.QualityCommand(request)
}
