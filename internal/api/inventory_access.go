package api

import (
	"net/http"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// Who may see and change what in the inventory. A component belongs to a home Project, and a person who owns another
// Project cannot take it, change its rules or read it unless they may read its repository: the inventory never shows
// more than the repositories and Projects the caller already sees.

// viewScope is what a caller may see: every Project (an administrator of every repository), or the Projects that hold a
// repository they may read, and those repositories.
type viewScope struct {
	all     bool
	units   map[string]bool
	flights map[string]bool
}

func (s *Server) seenBy(r *http.Request) (viewScope, error) {
	if s.mayManage(r) {
		return viewScope{all: true}, nil
	}
	by, _, _, err := s.squadronData(r)
	if err != nil {
		return viewScope{}, err
	}
	v := viewScope{units: map[string]bool{}, flights: map[string]bool{}}
	for unit, rows := range by {
		for _, f := range rows {
			v.flights[f.Name] = true
			if unit != "" {
				v.units[unit] = true
			}
		}
	}
	return v, nil
}

// mayRead says whether the caller may see a component: its repository, or, for an image that has none, a Project of it
// that holds a repository the caller reads.
func (v viewScope) mayRead(c store.Component) bool {
	if v.all {
		return true
	}
	if c.Flight != "" {
		return v.flights[c.Flight]
	}
	for _, p := range c.Projects {
		if v.units[p] {
			return true
		}
	}
	return false
}

func (v viewScope) mayReadProject(p string) bool { return v.all || v.units[p] }

// mayChangeComponent says whether the caller may change what a component is and where it goes: an administrator, or the
// owner of its current home Project; a component with no home is an administrator's until someone owns it.
func (s *Server) mayChangeComponent(r *http.Request, c store.Component) bool {
	return s.mayManage(r) || (c.HomeProject != "" && s.projectOwner(r, c.HomeProject))
}

// mayTakeComponent says whether the caller may put a component under the Project: they edit that Project, may read the
// component, and either own its current home Project or the component has none yet. Owning the target alone is not
// enough: that would let anyone take another Project's repository by assigning it to their own.
func (s *Server) mayTakeComponent(r *http.Request, c store.Component, target string, v viewScope) bool {
	if !s.mayEditProject(r, target) || !v.mayRead(c) {
		return false
	}
	return s.mayManage(r) || c.HomeProject == "" || s.projectOwner(r, c.HomeProject)
}
