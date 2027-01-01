package main

func (s *CommunityAPI) CommunityQuality(room, share, hash string) (string, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return "", err
	}
	return c.QualitySnapshot(room, share, hash)
}
func (s *CommunityAPI) CommunityQualityAction(request string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.QualityCommand(request)
}

