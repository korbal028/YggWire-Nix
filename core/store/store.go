package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"yggwire/core/profile"
)

type Store struct {
	Profiles []profile.Profile `json:"profiles"`
	Selected int               `json:"selected"`
	Seed     string            `json:"seed"`
}

func Fresh() Store {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return Store{Seed: hex.EncodeToString(b)}
}
func (s Store) Validate() error {
	b, e := hex.DecodeString(s.Seed)
	if e != nil || len(b) != 32 {
		return errors.New("повреждена идентичность Yggdrasil")
	}
	if len(s.Profiles) > 100 {
		return errors.New("слишком много профилей")
	}
	for _, p := range s.Profiles {
		if e := p.Validate(); e != nil {
			return e
		}
	}
	return nil
}
func (s *Store) Add(p profile.Profile) error {
	if e := p.Validate(); e != nil {
		return e
	}
	for i, v := range s.Profiles {
		if v.ID == p.ID {
			s.Profiles[i] = p
			s.Selected = i
			return nil
		}
	}
	if len(s.Profiles) >= 100 {
		return errors.New("слишком много профилей")
	}
	s.Profiles = append(s.Profiles, p)
	s.Selected = len(s.Profiles) - 1
	return nil
}
