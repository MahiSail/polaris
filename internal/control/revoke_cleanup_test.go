package control

import (
	"testing"
)

func TestRevokeNodeCleansRouteRulesPingTasksAndChainedListeners(t *testing.T) {
	ctx := t.Context()
	store := createTestStore(t)

	keptNode := createTestNode(t, store, "kept-node", "198.51.100.1")
	goneNode := createTestNode(t, store, "gone-node", "203.0.113.2")

	key, _, err := store.CreateRealityKey(ctx, "gone-reality-key")
	if err != nil {
		t.Fatalf("create reality key: %v", err)
	}
	goneListener, err := store.CreateListener(ctx, Listener{
		NodeID:      goneNode,
		Name:        "gone-in",
		Domain:      "gone.example.com",
		ListenAddr:  "127.0.0.1",
		Port:        443,
		BackendPort: 20443,
		Enabled:     true,
		Spec: ProtocolSpec{
			Protocol: "vless",
			Network:  "tcp",
			TLS:      TLSOptions{Enabled: true},
			Reality: RealityOptions{
				Enabled:         true,
				KeyID:           key.ID,
				ShortIDs:        []string{"1a2b3c4d"},
				HandshakeServer: "www.microsoft.com",
				HandshakePort:   443,
			},
		},
	})
	if err != nil {
		t.Fatalf("create gone listener: %v", err)
	}
	goneEndpoint, err := store.CreateEndpoint(ctx, Endpoint{
		ListenerID: goneListener.ID,
		Name:       "gone-ep",
		Alias:      "gone-alias",
		Enabled:    true,
	}, EndpointCredentials{UUID: "11111111-1111-1111-1111-111111111111"})
	if err != nil {
		t.Fatalf("create gone endpoint: %v", err)
	}
	if _, err := store.CreateIngressRoute(ctx, IngressRoute{
		NodeID:        goneNode,
		ListenerID:    goneListener.ID,
		ListenAddress: "0.0.0.0",
		Port:          443,
		SNI:           "www.microsoft.com",
		Enabled:       true,
	}); err != nil {
		t.Fatalf("create ingress route: %v", err)
	}

	keptListener, err := store.CreateListener(ctx, Listener{
		NodeID:     keptNode,
		Name:       "kept-in",
		Domain:     "kept.example.com",
		ListenAddr: "0.0.0.0",
		Port:       8443,
		Enabled:    true,
		Spec:       ProtocolSpec{Protocol: "vless", Network: "tcp", Transport: TransportOptions{Type: "httpupgrade"}},
	})
	if err != nil {
		t.Fatalf("create kept listener: %v", err)
	}
	keptEndpoint, err := store.CreateEndpoint(ctx, Endpoint{
		ListenerID: keptListener.ID,
		Name:       "kept-ep",
		Alias:      "kept-alias",
		Enabled:    true,
		OutboundID: ChainOutboundPrefix + goneEndpoint.ID,
	}, EndpointCredentials{UUID: "22222222-2222-2222-2222-222222222222"})
	if err != nil {
		t.Fatalf("create kept endpoint: %v", err)
	}

	goneRule, err := store.CreateRouteRule(ctx, RouteRule{
		NodeID:       goneNode,
		NodeIDs:      []string{goneNode},
		Priority:     10,
		Enabled:      true,
		DomainSuffix: []string{"example.org"},
		Action:       "direct",
	})
	if err != nil {
		t.Fatalf("create gone-only route rule: %v", err)
	}
	sharedRule, err := store.CreateRouteRule(ctx, RouteRule{
		NodeID:       goneNode,
		NodeIDs:      []string{goneNode, keptNode},
		Priority:     20,
		Enabled:      true,
		DomainSuffix: []string{"example.net"},
		Action:       "reject",
	})
	if err != nil {
		t.Fatalf("create shared route rule: %v", err)
	}

	goneProbe := PingTask{Name: "gone-only", Target: "1.1.1.1:443", Interval: 60, AutoJoin: false, NodeIDs: []string{goneNode}}
	if err := store.SavePingTask(ctx, &goneProbe); err != nil {
		t.Fatalf("save gone probe: %v", err)
	}
	sharedProbe := PingTask{Name: "shared", Target: "8.8.8.8:53", Interval: 60, AutoJoin: false, NodeIDs: []string{goneNode, keptNode}}
	if err := store.SavePingTask(ctx, &sharedProbe); err != nil {
		t.Fatalf("save shared probe: %v", err)
	}

	if err := store.RevokeNode(ctx, goneNode); err != nil {
		t.Fatalf("RevokeNode: %v", err)
	}

	ingressRoutes, err := store.ListIngressRoutes(ctx, "")
	if err != nil {
		t.Fatalf("ListIngressRoutes: %v", err)
	}
	if len(ingressRoutes) != 0 {
		t.Fatalf("expected 0 ingress routes, got %#v", ingressRoutes)
	}

	listeners, err := store.ListListeners(ctx, "")
	if err != nil {
		t.Fatalf("ListListeners: %v", err)
	}
	if len(listeners) != 1 || listeners[0].ID != keptListener.ID {
		t.Fatalf("unexpected listeners after revoke: %#v", listeners)
	}
	endpoints, err := store.ListEndpoints(ctx, "")
	if err != nil {
		t.Fatalf("ListEndpoints: %v", err)
	}
	if len(endpoints) != 1 || endpoints[0].ID != keptEndpoint.ID || endpoints[0].OutboundID != "direct" {
		t.Fatalf("unexpected endpoints after revoke: %#v", endpoints)
	}

	rules, err := store.ListRouteRules(ctx, "")
	if err != nil {
		t.Fatalf("ListRouteRules: %v", err)
	}
	if len(rules) != 1 || rules[0].ID != sharedRule.ID || rules[0].NodeID != keptNode || len(rules[0].NodeIDs) != 1 || rules[0].NodeIDs[0] != keptNode {
		t.Fatalf("unexpected route rules after revoke (goneRule=%s): %#v", goneRule.ID, rules)
	}

	tasks, err := store.ListPingTasks(ctx)
	if err != nil {
		t.Fatalf("ListPingTasks: %v", err)
	}
	if len(tasks) != 1 || tasks[0].ID != sharedProbe.ID || len(tasks[0].NodeIDs) != 1 || tasks[0].NodeIDs[0] != keptNode {
		t.Fatalf("unexpected ping tasks after revoke: %#v", tasks)
	}
}

func TestMigrateCleansUpLegacyRevokedNodeResources(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	ctx := t.Context()
	keptNode := createTestNode(t, store, "kept-legacy", "198.51.100.10")
	goneNode := createTestNode(t, store, "gone-legacy", "203.0.113.20")

	keptListener, err := store.CreateListener(ctx, Listener{
		NodeID: keptNode, Name: "kept", Domain: "kept.example.com", ListenAddr: "0.0.0.0", Port: 8443, Enabled: true,
		Spec: ProtocolSpec{Protocol: "vless", Network: "tcp", Transport: TransportOptions{Type: "httpupgrade"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	keptEndpoint, err := store.CreateEndpoint(ctx, Endpoint{
		ListenerID: keptListener.ID, Name: "kept-u", Alias: "kept-alias", Enabled: true,
	}, EndpointCredentials{UUID: "22222222-2222-2222-2222-222222222221"})
	if err != nil {
		t.Fatal(err)
	}
	goneListener, err := store.CreateListener(ctx, Listener{
		NodeID: goneNode, Name: "gone", Domain: "gone.example.com", ListenAddr: "0.0.0.0", Port: 8443, Enabled: true,
		Spec: ProtocolSpec{Protocol: "vless", Network: "tcp", Transport: TransportOptions{Type: "httpupgrade"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	goneEndpoint, err := store.CreateEndpoint(ctx, Endpoint{
		ListenerID: goneListener.ID, Name: "gone-u", Alias: "gone-alias", Enabled: true,
	}, EndpointCredentials{UUID: "22222222-2222-2222-2222-222222222222"})
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateMihomoProxyGroup(ctx, MihomoProxyGroup{
		Name:     "legacy-group",
		Strategy: "select",
		Members:  []MihomoGroupMember{{Kind: "endpoint", ID: keptEndpoint.ID}, {Kind: "endpoint", ID: goneEndpoint.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Simulate legacy data where the node was marked revoked without cascading cleanup.
	if _, err := store.db.ExecContext(ctx, `UPDATE nodes SET revoked_at = ? WHERE id = ?`, nowUnix(), goneNode); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer reopened.Close()

	listeners, err := reopened.ListListeners(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(listeners) != 1 || listeners[0].ID != keptListener.ID {
		t.Fatalf("expected only kept listener after migration, got %#v", listeners)
	}
	endpoints, err := reopened.ListEndpoints(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(endpoints) != 1 || endpoints[0].ID != keptEndpoint.ID {
		t.Fatalf("expected only kept endpoint after migration, got %#v", endpoints)
	}
	groups, err := reopened.ListMihomoProxyGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].ID != group.ID || len(groups[0].Members) != 1 || groups[0].Members[0].ID != keptEndpoint.ID {
		t.Fatalf("expected legacy group to drop revoked node endpoint, got %#v", groups)
	}
}
