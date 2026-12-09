package kyce

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// CreateSchedule adds a schedule (tool or the person). own is the project
// of the chat the tool is called in: a.Project nil means that one.
func (s *Store) CreateSchedule(a ScheduleArgs, own string, now time.Time, zone *time.Location) (Schedule, error) {
	return s.saveSchedule("", a, own, now, zone)
}

// UpdateSchedule is the person's change of a schedule: title, task, time,
// skills and project; its runs so far and its pause stay.
func (s *Store) UpdateSchedule(id string, a ScheduleArgs, now time.Time, zone *time.Location) (Schedule, error) {
	return s.saveSchedule(id, a, "", now, zone)
}

func (s *Store) saveSchedule(id string, a ScheduleArgs, own string, now time.Time, zone *time.Location) (Schedule, error) {
	var made Schedule
	exists := func(name string) bool {
		_, ok, err := lockedSkills{s}.skill(name)
		return err == nil && ok
	}
	err := s.UpdateSchedules(func(list []Schedule) ([]Schedule, bool, error) {
		raw := own
		if a.Project != nil {
			raw = *a.Project
		}
		project, err := s.resolveProjectLocked(raw)
		if err != nil {
			return nil, false, err
		}
		if id == "" {
			made, err = NewSchedule(a, len(list), exists, project, now, zone)
			if err != nil {
				return nil, false, err
			}
			return append(list, made), true, nil
		}
		i := slices.IndexFunc(list, func(x Schedule) bool { return x.ID == id })
		if i < 0 {
			return nil, false, noSchedule(id)
		}
		x := list[i]
		if err := x.set(a, exists, project, now, zone); err != nil {
			return nil, false, err
		}
		list[i], made = x, x
		return list, true, nil
	})
	return made, err
}

// ScheduleLine is the line of a schedule for the model, with the name of
// its project.
func (s *Store) ScheduleLine(x Schedule, zone *time.Location) string {
	name := ""
	if x.Project != "" {
		if p, err := s.Project(x.Project); err == nil {
			name = p.Name
		}
	}
	return x.Line(zone, name)
}

// ScheduleByID finds a schedule.
func (s *Store) ScheduleByID(id string) (Schedule, error) {
	list, err := s.Schedules()
	if err != nil {
		return Schedule{}, err
	}
	if i := slices.IndexFunc(list, func(x Schedule) bool { return x.ID == id }); i >= 0 {
		return list[i], nil
	}
	return Schedule{}, noSchedule(id)
}

// PauseSchedule pauses or resumes a schedule.
func (s *Store) PauseSchedule(id string, paused bool, now time.Time, zone *time.Location) (Schedule, error) {
	var out Schedule
	err := s.UpdateSchedules(func(list []Schedule) ([]Schedule, bool, error) {
		i := slices.IndexFunc(list, func(x Schedule) bool { return x.ID == id })
		if i < 0 {
			return nil, false, noSchedule(id)
		}
		if err := list[i].SetPaused(paused, now, zone); err != nil {
			return nil, false, err
		}
		out = list[i]
		return list, true, nil
	})
	return out, err
}

// RemoveSchedule deletes a schedule.
func (s *Store) RemoveSchedule(id string) (Schedule, error) {
	var out Schedule
	err := s.UpdateSchedules(func(list []Schedule) ([]Schedule, bool, error) {
		i := slices.IndexFunc(list, func(x Schedule) bool { return x.ID == id })
		if i < 0 {
			return nil, false, noSchedule(id)
		}
		out = list[i]
		return slices.Delete(list, i, i+1), true, nil
	})
	return out, err
}

// NoteFired records a run of a schedule (see Schedule.Fired); a one-time
// schedule is gone afterwards. errText notes a run that could not start.
func (s *Store) NoteFired(id, chat, errText string, manual bool, now time.Time, zone *time.Location) error {
	return s.UpdateSchedules(func(list []Schedule) ([]Schedule, bool, error) {
		i := slices.IndexFunc(list, func(x Schedule) bool { return x.ID == id })
		if i < 0 {
			return list, false, nil // removed meanwhile
		}
		list[i].Error = errText
		if list[i].Fired(chat, manual, now, zone) {
			return slices.Delete(list, i, i+1), true, nil
		}
		return list, true, nil
	})
}

// ScheduleTool runs the tool schedule. scheduled: the asking run is a
// scheduled one, which cannot create, resume or start schedules. own is
// the project of the chat it is called in (the default of create). fire
// starts a run of a schedule now and returns its chat.
func (s *Store) ScheduleTool(raw json.RawMessage, scheduled bool, own string, now time.Time, zone *time.Location, fire func(Schedule) (string, error)) (string, error) {
	var a ScheduleArgs
	if err := decodeArgs(raw, &a); err != nil {
		return "", err
	}
	id := strings.TrimSpace(a.ID)
	if scheduled && (a.Action == "create" || a.Action == "resume" || a.Action == "run") {
		return "", errors.New("Ein geplanter Lauf legt keine Zeitpläne an und startet keine")
	}
	switch a.Action {
	case "create":
		made, err := s.CreateSchedule(a, own, now, zone)
		if err != nil {
			return "", err
		}
		return "Zeitplan angelegt: " + s.ScheduleLine(made, zone), nil
	case "list":
		list, err := s.Schedules()
		if err != nil {
			return "", err
		}
		if len(list) == 0 {
			return "Keine Zeitpläne.", nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Zeitpläne (%d von %d):", len(list), ScheduleMax)
		for _, x := range list {
			b.WriteString("\n- " + s.ScheduleLine(x, zone))
		}
		return b.String(), nil
	case "pause", "resume":
		x, err := s.PauseSchedule(id, a.Action == "pause", now, zone)
		if err != nil {
			return "", err
		}
		if a.Action == "pause" {
			return "Zeitplan pausiert: " + s.ScheduleLine(x, zone), nil
		}
		return "Zeitplan läuft wieder: " + s.ScheduleLine(x, zone), nil
	case "remove":
		x, err := s.RemoveSchedule(id)
		if err != nil {
			return "", err
		}
		return "Zeitplan „" + x.Title + "“ gelöscht.", nil
	case "run":
		x, err := s.ScheduleByID(id)
		if err != nil {
			return "", err
		}
		if fire == nil {
			return "", errors.New("Zeitplan konnte nicht starten")
		}
		chat, err := fire(x)
		if err != nil {
			return "", errors.New("Zeitplan konnte nicht starten")
		}
		if err := s.NoteFired(x.ID, chat, "", true, now, zone); err != nil {
			return "", err
		}
		return "Zeitplan gestartet; das Ergebnis kommt als Benachrichtigung.", nil
	}
	return "", errors.New("action ist create, list, pause, resume, remove oder run")
}

// notFound is ErrNotFound with a German text for the model.
type notFound struct{ msg string }

func (e notFound) Error() string        { return e.msg }
func (e notFound) Is(target error) bool { return target == ErrNotFound }

func noSchedule(id string) error {
	return notFound{"Kein Zeitplan „" + cut(id, 60) + "“. Die ids zeigt action list."}
}
