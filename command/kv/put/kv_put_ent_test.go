// +build consulent

package put

import (
	"bytes"
	"github.com/hashicorp/consul/agent/structs"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
)

func TestKVPutCommand_Namespaced(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, t.Name(), ``)
	defer a.Shutdown()
	client := a.Client()

	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	ui := cli.NewMockUi()
	c := New(ui)

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-ns", "foo",
		"foo", "bar",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	q := api.QueryOptions{Namespace: "foo"}
	data, _, err := client.KV().Get("foo", &q)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(data.Value, []byte("bar")) {
		t.Errorf("bad: %#v", data.Value)
	}
}

func TestKVPutCommand_CAS_Namespaced(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, t.Name(), ``)
	defer a.Shutdown()
	client := a.Client()

	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create the initial pair so it has a ModifyIndex.
	pair := &api.KVPair{
		Key:   "foo",
		Value: []byte("bar"),
	}
	w := api.WriteOptions{Namespace: "foo"}
	if _, err := client.KV().Put(pair, &w); err != nil {
		t.Fatalf("err: %#v", err)
	}

	ui := cli.NewMockUi()
	c := New(ui)

	qOpts := api.QueryOptions{Namespace: "foo"}
	data, _, err := client.KV().Get("foo", &qOpts)
	if err != nil {
		t.Fatal(err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-ns", "foo",
		"-cas",
		"-modify-index", strconv.FormatUint(data.ModifyIndex, 10),
		"foo", "new value",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	data, _, err = client.KV().Get("foo", &qOpts)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(data.Value, []byte("new value")) {
		t.Errorf("bad: %#v", data.Value)
	}
}

func TestKVPutCommand_AcquireRelease_Namespaced(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, t.Name(), ``)
	defer a.Shutdown()
	client := a.Client()

	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	ui := cli.NewMockUi()
	c := New(ui)

	// Create a node and a session
	catalog := client.Catalog()
	cr := api.CatalogRegistration{
		Node:    "consul",
		Address: "127.0.0.2",
		Checks: api.HealthChecks{
			{
				Node:    "consul",
				CheckID: string(structs.SerfCheckID),
				Status:  api.HealthPassing,
			},
		},
	}
	_, err := catalog.Register(&cr, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	session := client.Session()
	wOpts := api.WriteOptions{Namespace: "foo"}
	id, _, err := session.Create(&api.SessionEntry{Name: "test", Node: "consul"}, &wOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-ns", "foo",
		"-session", id,
		"-acquire",
		"leader",
	}

	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	output := ui.OutputWriter.String()
	if !strings.Contains(output, "Lock acquired on: leader") {
		t.Fatalf("should have acquired lock: %s", output)
	}

	// Reset buffers
	ui.OutputWriter.Reset()
	ui.ErrorWriter.Reset()

	// Reset flags
	c = New(ui)

	args = []string{
		"-http-addr=" + a.HTTPAddr(),
		"-ns", "foo",
		"-session", id,
		"-release",
		"leader",
	}

	code = c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	output = ui.OutputWriter.String()
	if !strings.Contains(output, "Lock released on: leader") {
		t.Fatalf("should have released lock: %s", output)
	}
}
