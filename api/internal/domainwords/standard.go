package domainwords

import (
	"reflect"
	"slices"
	"sync"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/templates"
)

// Coach's first line says a domain was prepared from KIFF's rules only
// when it is one of KIFF's templates as shipped. The one change it may
// carry is what the template's header asks of whoever saves it: the
// account's unit and scale on its amounts. Anything else (a state, a
// limit, an action, a role, an approval) makes the rules Coach's own,
// and the first line says so.
var (
	shippedOnce sync.Once
	shipped     map[string]domain.Spec
)

func shippedSpecs() map[string]domain.Spec {
	shippedOnce.Do(func() {
		shipped = map[string]domain.Spec{}
		for _, t := range templates.List() {
			full, err := templates.Get(t.Slug)
			if err != nil {
				continue
			}
			p, err := domain.ParseAndBuild(full.YAML, executors.DefaultRegistry())
			if err != nil {
				continue
			}
			shipped[p.Spec.Domain] = p.Spec
		}
	})
	return shipped
}

// asShipped reports whether spec is the template of its own slug, but for
// the unit and scale on its parameters and any names it carries.
func asShipped(spec domain.Spec) bool {
	t, ok := shippedSpecs()[spec.Domain]
	return ok && reflect.DeepEqual(shape(spec), shape(t))
}

func shape(s domain.Spec) domain.Spec {
	s.Names = nil
	s.Actions = slices.Clone(s.Actions)
	for i, a := range s.Actions {
		a.Parameters = slices.Clone(a.Parameters)
		for j := range a.Parameters {
			a.Parameters[j].Unit, a.Parameters[j].Scale = "", 0
		}
		s.Actions[i] = a
	}
	return s
}
