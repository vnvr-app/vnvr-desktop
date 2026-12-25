package installer

// The installer's price list and the papers of a project: quotes, acceptance
// records and check runs.

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// Methods of the price list and the documents.
const (
	MethodPriceSave = "price.save"
	MethodPriceDel  = "price.delete"
	MethodDocSave   = "doc.save"
	MethodDocList   = "doc.list"
	MethodDocDel    = "doc.delete"
	MethodModelSave = "model.save"
	MethodModelDel  = "model.delete"
	MethodListSave  = "checklist.save"
	MethodListDel   = "checklist.delete"
)

const (
	maxPrices    = 500
	maxModels    = 500
	maxLists     = 50
	maxListItems = 50
	maxNote      = 500
	maxPrice     = 1_000_000_000_000
	maxDocData   = 256 << 10
	maxDocs      = 100 // per project
	maxCheckRuns = 10  // per project; older runs are dropped
)

func (s *Service) savePrice(p Price) (any, error) {
	p.Name, p.Unit = strings.TrimSpace(p.Name), strings.TrimSpace(p.Unit)
	if p.Name == "" || tooLong(maxName, p.Name) || tooLong(32, p.Unit) || p.Price < 0 || p.Price > maxPrice {
		return nil, invalid("price")
	}
	err := s.update(func(st *state) error {
		if p.ID == "" {
			if len(st.Prices) >= maxPrices {
				return invalid("price")
			}
			p.ID = newID()
			st.Prices = append(st.Prices, p)
			return nil
		}
		i := slices.IndexFunc(st.Prices, func(x Price) bool { return x.ID == p.ID })
		if i < 0 {
			return ErrNotFound
		}
		st.Prices[i] = p
		return nil
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Service) deletePrice(p idParams) (any, error) {
	return nil, s.update(func(st *state) error {
		n := len(st.Prices)
		st.Prices = slices.DeleteFunc(st.Prices, func(x Price) bool { return x.ID == p.ID })
		if len(st.Prices) == n {
			return ErrNotFound
		}
		return nil
	})
}

// saveChecklist adds or replaces a list and moves it to the end. Blank items
// are dropped and an item is kept once.
func (s *Service) saveChecklist(c Checklist) (any, error) {
	c.Name = strings.TrimSpace(c.Name)
	items := []string{}
	for _, item := range c.Items {
		if item = strings.TrimSpace(item); item != "" && !slices.Contains(items, item) {
			items = append(items, item)
		}
	}
	c.Items = items
	if c.Name == "" || tooLong(maxName, c.Name) || tooLong(maxName, items...) || len(items) == 0 || len(items) > maxListItems {
		return nil, invalid("checklist")
	}
	err := s.update(func(st *state) error {
		if c.ID == "" {
			if len(st.Checklists) >= maxLists {
				return invalid("checklist")
			}
			c.ID = newID()
		} else {
			i := slices.IndexFunc(st.Checklists, func(x Checklist) bool { return x.ID == c.ID })
			if i < 0 {
				return ErrNotFound
			}
			st.Checklists = slices.Delete(st.Checklists, i, i+1)
		}
		st.Checklists = append(st.Checklists, c)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (s *Service) deleteChecklist(p idParams) (any, error) {
	return nil, s.update(func(st *state) error {
		n := len(st.Checklists)
		st.Checklists = slices.DeleteFunc(st.Checklists, func(x Checklist) bool { return x.ID == p.ID })
		if len(st.Checklists) == n {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Service) saveModel(m Model) (any, error) {
	m.Name, m.Brand, m.Note = strings.TrimSpace(m.Name), strings.TrimSpace(m.Brand), strings.TrimSpace(m.Note)
	within := func(v, max float64) bool { return v >= 0 && v <= max }
	if m.Name == "" || tooLong(maxName, m.Name) || tooLong(maxName, m.Brand) || tooLong(maxNote, m.Note) ||
		!within(m.ResolutionMP, 200) || !within(m.HFOVDeg, 360) || !within(m.Watts, 1000) {
		return nil, invalid("model")
	}
	err := s.update(func(st *state) error {
		if m.ID == "" {
			if len(st.Models) >= maxModels {
				return invalid("model")
			}
			m.ID = newID()
			st.Models = append(st.Models, m)
			return nil
		}
		i := slices.IndexFunc(st.Models, func(x Model) bool { return x.ID == m.ID })
		if i < 0 {
			return ErrNotFound
		}
		st.Models[i] = m
		return nil
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (s *Service) deleteModel(p idParams) (any, error) {
	return nil, s.update(func(st *state) error {
		n := len(st.Models)
		st.Models = slices.DeleteFunc(st.Models, func(x Model) bool { return x.ID == p.ID })
		if len(st.Models) == n {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Service) saveDocument(d Document) (any, error) {
	var compact bytes.Buffer
	if json.Compact(&compact, d.Data) != nil || compact.Len() > maxDocData || !bytes.HasPrefix(compact.Bytes(), []byte("{")) {
		return nil, invalid("document")
	}
	d.Data = compact.Bytes()
	if d.Kind != DocQuote && d.Kind != DocAcceptance && d.Kind != DocCheck && d.Kind != DocSurvey {
		return nil, invalid("document")
	}
	d.At = s.now().UnixMilli()
	err := s.update(func(st *state) error {
		if st.project(d.ProjectID) == nil {
			return invalid("project")
		}
		if d.ID != "" {
			i := slices.IndexFunc(st.Documents, func(x Document) bool { return x.ID == d.ID })
			if i < 0 || st.Documents[i].ProjectID != d.ProjectID || st.Documents[i].Kind != d.Kind {
				return ErrNotFound
			}
			st.Documents[i] = d
			return nil
		}
		same, total := 0, 0
		for _, x := range st.Documents {
			if x.ProjectID == d.ProjectID {
				total++
				if x.Kind == d.Kind {
					same++
				}
			}
		}
		if d.Kind == DocCheck {
			// Documents are appended: the first ones are the oldest.
			drop := same - maxCheckRuns + 1
			st.Documents = slices.DeleteFunc(st.Documents, func(x Document) bool {
				if drop > 0 && x.ProjectID == d.ProjectID && x.Kind == DocCheck {
					drop--
					total--
					return true
				}
				return false
			})
		}
		if total >= maxDocs {
			return invalid("This project has too many documents: delete one first")
		}
		d.ID = newID()
		st.Documents = append(st.Documents, d)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return d, nil
}

type docListParams struct {
	ProjectID string `json:"projectId"`
}

type docList struct {
	Documents []Document `json:"documents"`
}

// listDocuments returns a project's documents, newest first.
func (s *Service) listDocuments(p docListParams) (any, error) {
	out := docList{Documents: []Document{}}
	for _, d := range s.state.Documents {
		if d.ProjectID == p.ProjectID {
			out.Documents = append(out.Documents, d)
		}
	}
	slices.SortStableFunc(out.Documents, func(a, b Document) int { return int(b.At - a.At) })
	return out, nil
}

func (s *Service) deleteDocument(p idParams) (any, error) {
	return nil, s.update(func(st *state) error {
		n := len(st.Documents)
		st.Documents = slices.DeleteFunc(st.Documents, func(x Document) bool { return x.ID == p.ID })
		if len(st.Documents) == n {
			return ErrNotFound
		}
		return nil
	})
}
