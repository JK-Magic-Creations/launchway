package inspect

import (
	"strings"
	"testing"
)

func eventTree() *Tree {
	exit := 137
	pod := func(name, parent string, evs ...Event) Node {
		return Node{ID: "Pod/shop/" + name, Kind: "Pod", Namespace: "shop", Name: name, Parent: parent, Health: Healthy,
			Containers: []Container{{Name: "app", Image: "shop:1", Ready: true, State: "running", Restarts: 2, ExitCode: &exit}}, Events: evs}
	}
	return &Tree{Namespaces: []string{"shop"}, Nodes: []Node{
		{ID: "ReplicaSet/shop/rs1", Kind: "ReplicaSet", Namespace: "shop", Name: "rs1", Role: RoleStable},
		pod("a", "ReplicaSet/shop/rs1", Event{Type: "Normal", Reason: "Pulled", Message: "image ready", Last: 20}, Event{Type: "Warning", Reason: "BackOff", Message: "restarting", Last: 40, Count: 3}),
		pod("b", "ReplicaSet/shop/rs1", Event{Type: "Normal", Reason: "Started", Message: "started", Last: 30}),
		pod("c", "ReplicaSet/shop/other"),
	}}
}

func TestPodEventsMergeInTimeOrder(t *testing.T) {
	ev, _, err := eventTree().PodEvents(EventsParams{ReplicaSet: "rs1"})
	if err != nil || len(ev) != 3 {
		t.Fatalf("%v %+v", err, ev)
	}
	if ev[0].Last != 20 || ev[1].Pod != "b" || ev[2].Reason != "BackOff" {
		t.Fatalf("order: %+v", ev)
	}
	w, _, _ := eventTree().PodEvents(EventsParams{ReplicaSet: "rs1", Warnings: true})
	if len(w) != 1 || w[0].Type != "Warning" {
		t.Fatalf("warnings: %+v", w)
	}
	if _, _, err := eventTree().PodEvents(EventsParams{Pod: "not-in-the-release"}); err == nil {
		t.Fatal("a pod outside the tree was read")
	}
	if _, _, err := eventTree().PodEvents(EventsParams{}); err == nil {
		t.Fatal("no selector was accepted")
	}
}

func TestDescribePod(t *testing.T) {
	d, err := eventTree().Describe(DescribeParams{Pod: "a"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Name:       a", "Restarts:  2", "exit code 137", "BackOff", "x3"} {
		if !strings.Contains(d, want) {
			t.Errorf("missing %q in:\n%s", want, d)
		}
	}
	if _, err := eventTree().Describe(DescribeParams{Pod: "zzz"}); err == nil {
		t.Fatal("a pod outside the tree was described")
	}
}
