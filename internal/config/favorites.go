package config

type Favorite struct {
	Alias    string `json:"alias"`
	SQL      string `json:"sql"`
	Instance string `json:"instance"`
	Database string `json:"database"`
}

func (s *Store) Load() ([]Favorite, error) {
	storageMu.Lock()
	defer storageMu.Unlock()
	items := []Favorite{}
	if err := s.load(s.file(), s.profile, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Store) Save(items []Favorite) error {
	storageMu.Lock()
	defer storageMu.Unlock()
	var old []Favorite
	if err := s.load(s.file(), s.profile, &old); err != nil {
		return err
	}
	return s.save(s.file(), s.profile, items)
}
