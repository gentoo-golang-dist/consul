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
			expected := []IngressListener{
				{
					Port:     2222,
					Protocol: "tcp",
					Services: []IngressService{
						{
							Name:      "web",
							Partition: defaultPartition,
							Namespace: defaultNamespace,
						},
					},
				},
			}
			require.Equal(t, expected, readIngress.Listeners)

		case "bar":
			readIngress, ok := entry.(*IngressGatewayConfigEntry)
			require.True(t, ok)
			require.Equal(t, ingress2.Kind, readIngress.Kind)
			require.Equal(t, ingress2.Name, readIngress.Name)
			expected := []IngressListener{
				{
					Port:     3333,
					Protocol: "tcp",
					Services: []IngressService{
						{
							Name:      "web",
							Partition: defaultPartition,
							Namespace: ingress2.Namespace, // default to the config entry's
						},
					},
				},
				{
					Port:     4444,
					Protocol: "tcp",
					Services: []IngressService{
						{
							Name:      "api",
							Partition: defaultPartition,
							Namespace: "custom",
						},
					},
				},
			}
			require.Equal(t, expected, readIngress.Listeners)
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

			expected := []LinkedService{
				{
					Partition: defaultPartition,
					Namespace: "default",
					Name:      "web",
					CAFile:    "/etc/web/ca.crt",
					CertFile:  "/etc/web/client.crt",
					KeyFile:   "/etc/web/tls.key",
					SNI:       "mydomain",
				},
				{
					Partition: defaultPartition,
					Namespace: "custom",
					Name:      "web",
					CAFile:    "",
					CertFile:  "",
					KeyFile:   "",
					SNI:       "",
				},
			}

			require.Equal(t, expected, readTerminating.Services)

		case "bar":
			readTerminating, ok := entry.(*TerminatingGatewayConfigEntry)
			require.True(t, ok)
			require.Equal(t, terminating2.Kind, readTerminating.Kind)
			require.Equal(t, terminating2.Name, readTerminating.Name)
			require.Equal(t, terminating2.Namespace, readTerminating.Namespace)

			expected := []LinkedService{
				{
					Partition: defaultPartition,
					Namespace: "custom",
					Name:      "*",
					CAFile:    "/etc/certs/ca.crt",
					CertFile:  "/etc/certs/client.crt",
					KeyFile:   "/etc/certs/tls.key",
					SNI:       "mydomain",
				},
			}
			require.Equal(t, expected, readTerminating.Services)
		}
	}
}
