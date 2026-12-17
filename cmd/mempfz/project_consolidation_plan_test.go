package main

import (
	"reflect"
	"testing"

	"github.com/InnovationTeamPerformanze/mempfz/internal/project"
)

func TestPlanDetectedProjectConsolidation(t *testing.T) {
	candidates := []project.ProjectMatch{{Name: "MEMPFZ"}, {Name: " mempfz "}}
	before := append([]project.ProjectMatch(nil), candidates...)
	for _, tc := range []struct {
		answer  string
		sources []string
		invalid []string
	}{
		{"all", []string{"MEMPFZ", " mempfz "}, nil},
		{"a", []string{"MEMPFZ", " mempfz "}, nil},
		{"2, 1,2", []string{" mempfz ", "MEMPFZ", " mempfz "}, nil},
		{"1tail", []string{"MEMPFZ"}, nil}, // Preserve the existing fmt.Sscanf contract.
		{"1,x,2,y", nil, []string{"x"}},
		{"1,,2", nil, []string{""}},
		{"0", nil, []string{"0"}},
		{"3", nil, []string{"3"}},
		{"y", nil, []string{"y"}}, // Group-only alias must not expand this mode.
	} {
		t.Run(tc.answer, func(t *testing.T) {
			got := planDetectedProjectConsolidation("mempfz", candidates, tc.answer)
			want := projectConsolidationPlan{canonical: "mempfz", sources: tc.sources, invalidSelections: tc.invalid}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("plan=%+v want=%+v", got, want)
			}
			if !reflect.DeepEqual(candidates, before) {
				t.Fatal("planner modified candidate list")
			}
		})
	}
}

func TestPlanGroupedProjectConsolidation(t *testing.T) {
	group := projectGroup{Canonical: " mempfz ", Names: []string{"MEMPFZ", "mempfz", " mempfz "}}
	before := append([]string(nil), group.Names...)
	for _, tc := range []struct {
		answer  string
		sources []string
		invalid []string
	}{
		{"all", []string{"MEMPFZ", " mempfz "}, nil},
		{"a", []string{"MEMPFZ", " mempfz "}, nil},
		{"y", []string{"MEMPFZ", " mempfz "}, nil},
		{"yes", []string{"MEMPFZ", " mempfz "}, nil},
		{"3,2,1,3", []string{" mempfz ", "MEMPFZ", " mempfz "}, nil},
		{"2", nil, nil},
		{"1,x,3,,0", []string{"MEMPFZ", " mempfz "}, []string{"x", "", "0"}},
		{"4", nil, []string{"4"}},
	} {
		t.Run(tc.answer, func(t *testing.T) {
			got := planGroupedProjectConsolidation(group, tc.answer, "explicit-target")
			want := projectConsolidationPlan{canonical: "mempfz", renameTarget: "explicit-target", sources: tc.sources, invalidSelections: tc.invalid}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("plan=%+v want=%+v", got, want)
			}
			if group.Canonical != " mempfz " || !reflect.DeepEqual(group.Names, before) {
				t.Fatal("planner modified group")
			}
		})
	}

	unicode := planGroupedProjectConsolidation(projectGroup{Canonical: "cafe\u0301", Names: []string{"cafe\u0301", "café"}}, "all", "")
	if unicode.canonical != "café" || !reflect.DeepEqual(unicode.sources, []string{"cafe\u0301"}) {
		t.Fatalf("Unicode selection changed: %+v", unicode)
	}
}
