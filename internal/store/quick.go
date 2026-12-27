package store

import (
	"regexp"
	"strings"
	"time"
)

// Quick is what Sidetrack understood from one line of plain words.
type Quick struct {
	Title     string  `json:"title"`
	Due       string  `json:"due"`
	Repeat    string  `json:"repeat"`
	Priority  string  `json:"priority"`
	ProjectID int64   `json:"project_id"`
	Labels    []int64 `json:"labels"`
}

var (
	quickTag      = regexp.MustCompile(`(?:^|\s)#(\S+)$`)
	quickPriority = regexp.MustCompile(`(?i)(?:^|\s)!(high|medium|low)$`)
	quickRepeat   = regexp.MustCompile(`(?i)\s(?:every (day|weekday|week|month)|(daily|weekly|monthly))$`)
	quickDate     = regexp.MustCompile(`(?i)\s(?:on )?(today|tomorrow|(?:sun|mon|tues|wednes|thurs|fri|satur)day|\d{4}-\d\d-\d\d)$`)
	repeatWords   = map[string]string{"daily": "day", "weekly": "week", "monthly": "month"}
)

// ParseDay reads today, tomorrow, a weekday or 2027-01-31.
func (s *Store) ParseDay(word string) (string, bool) {
	word = strings.ToLower(strings.TrimSpace(word))
	now := s.Now()
	switch word {
	case "today":
		return s.Today(), true
	case "tomorrow":
		return now.AddDate(0, 0, 1).Format(time.DateOnly), true
	}
	for i := 1; i <= 7; i++ {
		if d := now.AddDate(0, 0, i); strings.EqualFold(d.Weekday().String(), word) {
			return d.Format(time.DateOnly), true
		}
	}
	_, ok := date(word)
	return word, ok
}

// ParseQuick reads "Call dentist tomorrow #life". It only looks at the end of
// the line, so a date inside a title stays part of the title.
func (s *Store) ParseQuick(text string) (Quick, error) {
	projects, err := s.Projects()
	if err != nil {
		return Quick{}, err
	}
	labels, err := s.Labels()
	if err != nil {
		return Quick{}, err
	}
	q := Quick{Title: strings.Join(strings.Fields(text), " "), Labels: []int64{}}
	take := func(re *regexp.Regexp, use func(m []string) bool) bool {
		m := re.FindStringSubmatch(q.Title)
		if m == nil || !use(m) {
			return false
		}
		q.Title = strings.TrimSpace(strings.TrimSuffix(q.Title, m[0]))
		return true
	}
	for {
		if take(quickTag, func(m []string) bool {
			slug := Slug(m[1])
			for _, p := range projects {
				if p.Slug == slug && q.ProjectID == 0 {
					q.ProjectID = p.ID
					return true
				}
			}
			for _, l := range labels {
				if Slug(l.Name) == slug {
					q.Labels = append(q.Labels, l.ID)
					return true
				}
			}
			return false
		}) {
			continue
		}
		if q.Priority == "" && take(quickPriority, func(m []string) bool { q.Priority = strings.ToLower(m[1]); return true }) {
			continue
		}
		if q.Repeat == "" && take(quickRepeat, func(m []string) bool {
			q.Repeat = strings.ToLower(m[1])
			if m[2] != "" {
				q.Repeat = repeatWords[strings.ToLower(m[2])]
			}
			return true
		}) {
			continue
		}
		if q.Due == "" && take(quickDate, func(m []string) bool {
			d, ok := s.ParseDay(m[1])
			if ok {
				q.Due = d
			}
			return ok
		}) {
			continue
		}
		return q, nil
	}
}

func (q Quick) Patch() Patch {
	p := Patch{Title: &q.Title, Due: &q.Due, Repeat: &q.Repeat, Priority: &q.Priority, Labels: &q.Labels}
	if q.ProjectID != 0 {
		p.ProjectID = &q.ProjectID
	}
	return p
}
