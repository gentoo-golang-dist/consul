// +build consulent

package api

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPI_ConfigEntries_IngressGateway_Namespaces(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "custom"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	config_entries := c.ConfigEntries()

	ingress1 := &IngressGatewayConfigEntry{
		Kind:      IngressGateway,
		Name:      "foo",
		Namespace: "default",
		Listeners: []IngressListener{
			{
				Port:     2222,
				Protocol: "tcp",
				Services: []IngressService{
					{
						Name: "web",
					},
				},
			},
		},
	}

	ingress2 := &IngressGatewayConfigEntry{
		Kind:      IngressGateway,
		Name:      "bar",
		Namespace: "custom",
		Listeners: []IngressListener{
			{
				Port:     3333,
				Protocol: "tcp",
				Services: []IngressService{
					{
						Name: "web",
					},
				},
			},
			{
				Port:     4444,
				Protocol: "tcp",
				Services: []IngressService{
					{
						Name:      "api",
						Namespace: "custom",
					},
				},
			},
		},
	}

	// set it
	_, wm, err := config_entries.Set(ingress1, nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// also set the second one
	_, wm, err = config_entries.Set(ingress2, nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// list them
	entries, qm, err := config_entries.List(IngressGateway, &QueryOptions{Namespace: "*"})
	require.NoError(t, err)
	require.NotNil(t, qm)
	require.NotEqual(t, 0, qm.RequestTime)
	require.Len(t, entries, 2)

	for _, entry := range entries {
		switch entry.GetName() {
		case "foo":
			// this also verifies that the update value was persisted and
			// the updated values are seen
			readIngress, ok := entry.(*IngressGatewayConfigEntry)
			require.True(t, ok)
			require.Equal(t, ingress1.Kind, readIngress.Kind)
			require.Equal(t, ingress1.Name, readIngress.Name)

			require.Len(t, readIngress.Listeners, 1)
			require.Equal(t, ingress1.Listeners[0].Port, readIngress.Listeners[0].Port)
			require.Equal(t, ingress1.Listeners[0].Protocol, readIngress.Listeners[0].Protocol)

			// The first service's namespace was not specified so it should default to the config entry's
			ingress1.Listeners[0].Services[0].Namespace = ingress1.Namespace
			require.Equal(t, ingress1.Listeners, readIngress.Listeners)

		case "bar":
			readIngress, ok := entry.(*IngressGatewayConfigEntry)
			require.True(t, ok)
			require.Equal(t, ingress2.Kind, readIngress.Kind)
			require.Equal(t, ingress2.Name, readIngress.Name)

			require.Len(t, readIngress.Listeners, 2)
			require.Equal(t, ingress2.Listeners[0].Port, readIngress.Listeners[0].Port)
			require.Equal(t, ingress2.Listeners[0].Protocol, readIngress.Listeners[0].Protocol)
			require.Equal(t, ingress2.Listeners[1].Port, readIngress.Listeners[1].Port)
			require.Equal(t, ingress2.Listeners[1].Protocol, readIngress.Listeners[1].Protocol)

			// The first service's namespace was not specified so it should default to the config entry's
			ingress2.Listeners[0].Services[0].Namespace = ingress2.Namespace
			require.Equal(t, ingress2.Listeners, readIngress.Listeners)
		}
	}
}

func TestAPI_ConfigEntries_TerminatingGateway_Namespaces(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "custom"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	configEntries := c.ConfigEntries()

	terminating1 := &TerminatingGatewayConfigEntry{
		Kind:      TerminatingGateway,
		Name:      "foo",
		Namespace: "default",
		Services: []LinkedService{
			{
				Name:     "web",
				CAFile:   "/etc/web/ca.crt",
				CertFile: "/etc/web/client.crt",
				KeyFile:  "/etc/web/tls.key",
				SNI:      "mydomain",
			},
			{
				Name:      "web",
				Namespace: "custom",
			},
		},
	}

	terminating2 := &TerminatingGatewayConfigEntry{
		Kind:      TerminatingGateway,
		Name:      "bar",
		Namespace: "custom",
		Services: []LinkedService{
			{
				Name:     "*",
				CAFile:   "/etc/certs/ca.crt",
				CertFile: "/etc/certs/client.crt",
				KeyFile:  "/etc/certs/tls.key",
				SNI:      "mydomain",
			},
		},
	}

	// set it
	_, wm, err := configEntries.Set(terminating1, nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// also set the second one
	_, wm, err = configEntries.Set(terminating2, nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// list them
	entries, qm, err := configEntries.List(TerminatingGateway, &QueryOptions{Namespace: "*"})
	require.NoError(t, err)
	require.NotNil(t, qm)
	require.NotEqual(t, 0, qm.RequestTime)
	require.Len(t, entries, 2)

	for _, entry := range entries {
		switch entry.GetName() {
		case "foo":
			readTerminating, ok := entry.(*TerminatingGatewayConfigEntry)
			require.True(t, ok)
			require.Equal(t, terminating1.Kind, readTerminating.Kind)
			require.Equal(t, terminating1.Name, readTerminating.Name)
			require.Equal(t, terminating1.Namespace, readTerminating.Namespace)

			// The first service's namespace was not specified so it should default to the config entry's
			terminating1.Services[0].Namespace = terminating1.Namespace
			require.Equal(t, terminating1.Services, readTerminating.Services)

		case "bar":
			readTerminating, ok := entry.(*TerminatingGatewayConfigEntry)
			require.True(t, ok)
			require.Equal(t, terminating2.Kind, readTerminating.Kind)
			require.Equal(t, terminating2.Name, readTerminating.Name)
			require.Equal(t, terminating2.Namespace, readTerminating.Namespace)

			// The first service's namespace was not specified so it should default to the config entry's
			terminating2.Services[0].Namespace = terminating2.Namespace
			require.Equal(t, terminating2.Services, readTerminating.Services)
		}
	}
}
