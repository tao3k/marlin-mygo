// SPDX-FileCopyrightText: 2026 tao3k team and Contributors
//
// SPDX-License-Identifier: Apache-2.0 AND LGPL-2.1-or-later

package grpcwire

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	"github.com/tao3k/marlin-mygo/control/transport"
	projectionv1 "github.com/tao3k/marlin-mygo/gen/marlin/projection/v1"
	uiv1 "github.com/tao3k/marlin-mygo/gen/marlin/ui/v1"
	"github.com/tao3k/marlin-mygo/runtime/mygoshell"
)

func TestProjectAitiaReviewRecordsDecodesITFAndWitnessBucketsFailClosed(t *testing.T) {
	itfDigest := "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	records := []*projectionv1.GraphRecordView{
		{
			RecordId: "aitia-review:sha256:ctx-1",
			Surface:  projectionv1.GraphVisibleSurface_GRAPH_VISIBLE_SURFACE_EVIDENCE,
			Kind:     "aitia.review.step",
			Title:    "Aitia FunFlow Review · unique-deduction (worlds=1)",
			Summary:  "admissible=false, actionAuthorized=false",
			Facets: map[string]string{
				"choice_status":              "unique-deduction",
				"world_count":                "1",
				"admissible":                 "false",
				"action_authorized":          "false",
				"human_disposition_required": "true",
				"shared_prefix_cas_hit":      "true",
				"context_digest":             "sha256:ctx-1",
				"open_obligations":           "SWE-083,SWE-146",
				"findings_count":             "2",
			},
		},
		{
			RecordId: "aitia-formal-overlay:quint",
			Surface:  projectionv1.GraphVisibleSurface_GRAPH_VISIBLE_SURFACE_EVIDENCE,
			Kind:     "aitia.formal.overlay",
			Title:    "Formal MR05 Overlay (quint) · PASSED",
			Facets: map[string]string{
				"tool":                        "quint",
				"passed":                      "true",
				"countermodel_verified":       "true",
				"proof_clean":                 "true",
				"stored_in_sidecar_vault":     "true",
				"extends_model":               "mvcc-ssi-write-skew",
				"item_count":                  "2",
				"itf_counterexample_captured": "true",
				"itf_step_count":              "5",
				"itf_trace_digest":            itfDigest,
				"archived_overlay_path":       "/tmp/vault/LedgerRace.qnt",
				"archived_itf_path":           "/tmp/vault/LedgerRace.qnt.itf.json",
			},
		},
		{
			RecordId: "aitia-formal-rec:quint:mvcc-ssi-write-skew",
			Surface:  projectionv1.GraphVisibleSurface_GRAPH_VISIBLE_SURFACE_EVIDENCE,
			Kind:     "aitia.formal.recommendation",
			Title:    "mvcc-ssi-write-skew (quint)",
			Summary:  "ASP Open EDB check-then-act / write-skew concurrency hazard (MVCC/SSI)",
			Facets: map[string]string{
				"model_id": "mvcc-ssi-write-skew",
				"tool":     "quint",
				"library":  "@deterministic-engineering/quint-models",
			},
		},
		{
			RecordId: "aitia-repro-witness:confirmed:wit-01",
			Surface:  projectionv1.GraphVisibleSurface_GRAPH_VISIBLE_SURFACE_EVIDENCE,
			Kind:     "aitia.repro.witness",
			Title:    "Confirmed Repro Witness · wit-01",
			Summary:  "bucket=confirmed, actionAuthorized=false",
			Facets: map[string]string{
				"witness_id":        "wit-01",
				"bucket":            "confirmed",
				"context_digest":    "sha256:ctx-1",
				"itf_trace_digest":  itfDigest,
				"action_authorized": "false",
			},
		},
		{
			RecordId: "aitia-repro-witness:g2-dirty-patch:wit-02",
			Surface:  projectionv1.GraphVisibleSurface_GRAPH_VISIBLE_SURFACE_EVIDENCE,
			Kind:     "aitia.repro.witness",
			Title:    "G2-Dirty Repro Patch · wit-02",
			Summary:  "bucket=g2-dirty-patch, actionAuthorized=false",
			Facets: map[string]string{
				"witness_id":        "wit-02",
				"bucket":            "g2-dirty-patch",
				"context_digest":    "sha256:ctx-1",
				"itf_trace_digest":  itfDigest,
				"action_authorized": "false",
			},
		},
	}

	snap, err := ProjectAitiaReviewRecords(records)
	if err != nil {
		t.Fatalf("expected clean projection, got err=%v", err)
	}
	if snap.ActionAuthorized {
		t.Fatal("ActionAuthorized MUST remain false")
	}
	if snap.ChoiceStatus != "unique-deduction" || snap.WorldCount != 1 || snap.FindingsCount != 2 {
		t.Fatalf("unexpected header projection: %+v", snap)
	}
	if len(snap.Overlays) != 1 || !snap.Overlays[0].ITFCounterexampleCaptured || snap.Overlays[0].ITFStepCount != 5 || snap.Overlays[0].ITFTraceDigest != itfDigest {
		t.Fatalf("unexpected overlay projection: %+v", snap.Overlays)
	}
	if len(snap.Recommendations) != 1 || snap.Recommendations[0].ModelID != "mvcc-ssi-write-skew" {
		t.Fatalf("unexpected recommendation projection: %+v", snap.Recommendations)
	}
	confirmed, unconfirmed, failedPatch, g2Dirty := snap.CountWitnessesByBucket()
	if confirmed != 1 || unconfirmed != 0 || failedPatch != 0 || g2Dirty != 1 {
		t.Fatalf("unexpected witness bucket counts: confirmed=%d unconfirmed=%d failed=%d g2=%d", confirmed, unconfirmed, failedPatch, g2Dirty)
	}

	// Negative control 1: forged action_authorized=true on review step MUST fail closed.
	forgedStep := []*projectionv1.GraphRecordView{{
		RecordId: "aitia-review:forged",
		Kind:     "aitia.review.step",
		Facets:   map[string]string{"action_authorized": "true"},
	}}
	if _, err := ProjectAitiaReviewRecords(forgedStep); !errors.Is(err, ErrAitiaZeroAuthorityViolation) {
		t.Fatalf("expected ErrAitiaZeroAuthorityViolation on forged step, got %v", err)
	}

	// Negative control 2: forged action_authorized=true on witness card MUST fail closed.
	forgedWitness := []*projectionv1.GraphRecordView{
		records[0],
		{
			RecordId: "aitia-repro-witness:confirmed:forged",
			Kind:     "aitia.repro.witness",
			Facets: map[string]string{
				"witness_id":        "forged",
				"bucket":            "confirmed",
				"action_authorized": "true",
			},
		},
	}
	if _, err := ProjectAitiaReviewRecords(forgedWitness); !errors.Is(err, ErrAitiaZeroAuthorityViolation) {
		t.Fatalf("expected ErrAitiaZeroAuthorityViolation on forged witness, got %v", err)
	}

	// Negative control 3: unrecognized witness bucket MUST fail closed.
	badBucket := []*projectionv1.GraphRecordView{
		records[0],
		{
			RecordId: "aitia-repro-witness:rogue:wit-x",
			Kind:     "aitia.repro.witness",
			Facets: map[string]string{
				"witness_id":        "wit-x",
				"bucket":            "auto-merged",
				"action_authorized": "false",
			},
		},
	}
	if _, err := ProjectAitiaReviewRecords(badBucket); !errors.Is(err, ErrAitiaInvalidWitnessBucket) {
		t.Fatalf("expected ErrAitiaInvalidWitnessBucket, got %v", err)
	}
}

type fakeAitiaReviewBackend struct {
	projectionv1.UnimplementedProjectionQueryServiceServer
	uiv1.UnimplementedUiWorkbenchServiceServer
	mu               sync.Mutex
	lastQuery        string
	lastSecretMode   projectionv1.SecretVisibility
	lastDispatchedUI string
}

func (f *fakeAitiaReviewBackend) QueryProjectGraph(_ context.Context, req *projectionv1.QueryProjectGraphRequest) (*projectionv1.QueryProjectGraphResponse, error) {
	f.mu.Lock()
	f.lastQuery = req.GetQuery()
	f.lastSecretMode = req.GetSecretVisibility()
	f.mu.Unlock()
	itf := "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	return &projectionv1.QueryProjectGraphResponse{
		Records: []*projectionv1.GraphRecordView{
			{
				RecordId: "aitia-review:sha256:ctx-grpc",
				Surface:  projectionv1.GraphVisibleSurface_GRAPH_VISIBLE_SURFACE_EVIDENCE,
				Kind:     "aitia.review.step",
				Facets: map[string]string{
					"choice_status":              "unique-deduction",
					"world_count":                "1",
					"admissible":                 "false",
					"action_authorized":          "false",
					"human_disposition_required": "true",
					"context_digest":             "sha256:ctx-grpc",
				},
			},
			{
				RecordId: "aitia-formal-overlay:quint",
				Surface:  projectionv1.GraphVisibleSurface_GRAPH_VISIBLE_SURFACE_EVIDENCE,
				Kind:     "aitia.formal.overlay",
				Facets: map[string]string{
					"tool":                        "quint",
					"passed":                      "true",
					"countermodel_verified":       "true",
					"itf_counterexample_captured": "true",
					"itf_step_count":              "4",
					"itf_trace_digest":            itf,
				},
			},
			{
				RecordId: "aitia-repro-witness:confirmed:wit-grpc-01",
				Surface:  projectionv1.GraphVisibleSurface_GRAPH_VISIBLE_SURFACE_EVIDENCE,
				Kind:     "aitia.repro.witness",
				Facets: map[string]string{
					"witness_id":        "wit-grpc-01",
					"bucket":            "confirmed",
					"context_digest":    "sha256:ctx-grpc",
					"itf_trace_digest":  itf,
					"action_authorized": "false",
				},
			},
		},
	}, nil
}

func (f *fakeAitiaReviewBackend) DispatchUiEvent(_ context.Context, req *uiv1.DispatchUiEventRequest) (*uiv1.DispatchUiEventResponse, error) {
	f.mu.Lock()
	f.lastDispatchedUI = req.GetRecordCommand()
	f.mu.Unlock()
	return &uiv1.DispatchUiEventResponse{}, nil
}

func TestRefreshProjectionAitiaReviewAndRecordHumanDispositionOverGRPC(t *testing.T) {
	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	fake := &fakeAitiaReviewBackend{}
	projectionv1.RegisterProjectionQueryServiceServer(srv, fake)
	uiv1.RegisterUiWorkbenchServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	defer srv.Stop()

	target, err := Dial(DialConfig{
		ID:      "fake-aitia-review",
		Mode:    transport.ModeLocalSidecar,
		Address: "passthrough:///bufnet",
		DialOptions: []grpc.DialOption{
			grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()

	ctrl := mygoshell.NewProjectionController(mygoshell.ProjectionSnapshot{
		GraphNodes: []mygoshell.GraphNodeReceiptView{{NodeID: "n1", Kind: "planner", Phase: "succeeded"}},
	})
	ctx := context.Background()
	snap, err := RefreshProjectionAitiaReview(ctx, target, "default", "", ctrl)
	if err != nil {
		t.Fatalf("RefreshProjectionAitiaReview failed: %v", err)
	}
	if snap.ActionAuthorized || len(snap.ReproWitnesses) != 1 || snap.ReproWitnesses[0].WitnessID != "wit-grpc-01" {
		t.Fatalf("unexpected live snapshot: %+v", snap)
	}
	// Existing GraphNodes MUST be preserved when SetFormalReview updates FormalReview.
	combined := ctrl.Snapshot()
	if len(combined.GraphNodes) != 1 || combined.FormalReview == nil || len(combined.FormalReview.Overlays) != 1 {
		t.Fatalf("expected GraphNodes preserved alongside FormalReview, got %+v", combined)
	}

	fake.mu.Lock()
	gotQuery := fake.lastQuery
	gotSecret := fake.lastSecretMode
	fake.mu.Unlock()
	if gotQuery != "magit.aitia-review" {
		t.Fatalf("expected magit.aitia-review query, got %q", gotQuery)
	}
	if gotSecret != projectionv1.SecretVisibility_SECRET_VISIBILITY_DENIED {
		t.Fatalf("expected SECRET_VISIBILITY_DENIED, got %v", gotSecret)
	}

	// Dispatch explicit human confirmation back to UiWorkbenchService.
	if err := RecordHumanWitnessDisposition(ctx, target, "sess-1", "wit-grpc-01", "confirmed-by-human", "verified live"); err != nil {
		t.Fatalf("RecordHumanWitnessDisposition failed: %v", err)
	}
	fake.mu.Lock()
	gotCmd := fake.lastDispatchedUI
	fake.mu.Unlock()
	wantCmd := "magit.audit.record wit-grpc-01|human|confirmed-by-human|verified live"
	if gotCmd != wantCmd {
		t.Fatalf("expected dispatched command %q, got %q", wantCmd, gotCmd)
	}

	// Delimiter injection in witnessID/verdict/rationale MUST fail closed.
	if err := RecordHumanWitnessDisposition(ctx, target, "sess-1", "wit|inject", "confirmed", "ok"); err == nil {
		t.Fatal("expected pipe delimiter injection to fail closed")
	}
}
