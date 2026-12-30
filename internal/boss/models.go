package boss

import (
	"cmp"
	"regexp"
	"slices"

	"rift/internal/protocol"
)

// Which models a boss may use, and what its work is given to (decision 0268).

const (
	maxSources  = 100
	maxHost     = 255
	maxModelLen = 200
)

var sourceIDs = regexp.MustCompile(`^(login:[a-z0-9-]{1,40}|provider:[A-Za-z0-9_-]{1,100})$`)

func modelsOf(k kept) *protocol.ModelLimit {
	l := protocol.ModelLimit{Sources: []protocol.AllowedSource{}}
	if k.Models != nil {
		l.On, l.Sources = k.Models.On, append(l.Sources, k.Models.Sources...)
	}
	return &l
}

func workerModelOf(k kept) *protocol.ModelChoice {
	c := protocol.ModelChoice{}
	if k.WorkerModel != nil {
		c = *k.WorkerModel
	}
	return &c
}

func (k *kept) modelsRule() *protocol.ModelLimitRule {
	if k.ModelsN == 0 {
		return nil
	}
	return &protocol.ModelLimitRule{N: k.ModelsN, Limit: *modelsOf(*k)}
}

func (k *kept) workerModelRule() *protocol.WorkerModelRule {
	if k.WorkerModelN == 0 {
		return nil
	}
	return &protocol.WorkerModelRule{N: k.WorkerModelN, Choice: *workerModelOf(*k)}
}

// cleanLimit writes equal limits the same.
func cleanLimit(l protocol.ModelLimit) (protocol.ModelLimit, error) {
	out := protocol.ModelLimit{On: l.On, Sources: []protocol.AllowedSource{}}
	for _, a := range l.Sources {
		switch {
		case !sourceIDs.MatchString(string(a.Source)) || len(a.Host) > maxHost:
			return out, &ValidationError{"不认识的模型来源"}
		case a.Host == protocol.UnknownHost:
			return out, &ValidationError{"还不知道它的内容会发给谁，不能放进名单"}
		case !slices.ContainsFunc(out.Sources, func(x protocol.AllowedSource) bool {
			return x == a || x.Source == a.Source && a.Source.Login() == ""
		}):
			out.Sources = append(out.Sources, a)
		}
	}
	if len(out.Sources) > maxSources {
		return out, &ValidationError{"模型来源太多"}
	}
	slices.SortFunc(out.Sources, func(a, b protocol.AllowedSource) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Host, b.Host))
	})
	return out, nil
}

func cleanChoice(c protocol.ModelChoice) (protocol.ModelChoice, error) {
	switch {
	case c.Agent == "":
		return protocol.ModelChoice{}, nil
	case !sourceIDs.MatchString(string(protocol.SourceOf(c.Agent, c.ProviderID))) || len(c.Model) > maxModelLen || !c.Effort.Valid():
		return c, &ValidationError{"不认识的模型"}
	case c.ProviderID != "" && c.Model == "":
		return c, &ValidationError{"请选择一个供应商的模型"}
	}
	return c, nil
}

// setModels takes in what of the two is there, and says whether that is a change. What work is given to goes back to
// what the boss uses once the limit leaves it out.
func (k *kept) setModels(limit *protocol.ModelLimit, choice *protocol.ModelChoice) (bool, error) {
	was, had := modelsOf(*k), workerModelOf(*k)
	now, c := *was, *had
	var err error
	if limit != nil {
		if now, err = cleanLimit(*limit); err != nil {
			return false, err
		}
	}
	if choice != nil {
		if c, err = cleanChoice(*choice); err != nil {
			return false, err
		}
	}
	if c.Agent != "" && !now.Names(protocol.SourceOf(c.Agent, c.ProviderID)) {
		if choice != nil {
			return false, &ValidationError{"“派出去默认用”的模型不在名单里，先在名单里打开它"}
		}
		c = protocol.ModelChoice{}
	}
	changed := false
	if written(now) != written(*was) {
		k.Models, k.ModelsN, changed = &now, k.ModelsN+1, true
	}
	if c != *had {
		k.WorkerModel, k.WorkerModelN, changed = &c, k.WorkerModelN+1, true
	}
	return changed, nil
}

// meetModels takes the later of two; of two changes made at once only what both allow is allowed, until the user has
// looked.
func (k *kept) meetModels(r *protocol.ModelLimitRule, w *protocol.WorkerModelRule) {
	switch {
	case r == nil || r.N < k.ModelsN:
	case r.N > k.ModelsN:
		l := r.Limit
		k.Models, k.ModelsN = &l, r.N
	case written(r.Limit) != written(*modelsOf(*k)):
		l := both(r.Limit, *modelsOf(*k))
		k.Models, k.Clash = &l, true
	}
	if w != nil && (w.N > k.WorkerModelN || w.N == k.WorkerModelN && written(w.Choice) < written(*workerModelOf(*k))) {
		c := w.Choice
		k.WorkerModel, k.WorkerModelN = &c, w.N
	}
}

func both(a, b protocol.ModelLimit) protocol.ModelLimit {
	switch {
	case !a.On:
		return b
	case !b.On:
		return a
	}
	out := protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{}}
	for _, x := range a.Sources {
		if slices.Contains(b.Sources, x) {
			out.Sources = append(out.Sources, x)
		}
	}
	return out
}

func soundModels(r *protocol.ModelLimitRule, w *protocol.WorkerModelRule) bool {
	if r != nil {
		l, err := cleanLimit(r.Limit)
		if err != nil || r.N < 1 || r.N > maxN || written(l) != written(r.Limit) {
			return false
		}
	}
	if w != nil {
		c, err := cleanChoice(w.Choice)
		if err != nil || w.N < 1 || w.N > maxN || c != w.Choice {
			return false
		}
	}
	return true
}
