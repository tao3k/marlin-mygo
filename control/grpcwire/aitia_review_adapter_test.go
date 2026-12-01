// SPDX-FileCopyrightText: 2026 tao3k team and Contributors
//
// SPDX-License-Identifier: Apache-2.0 AND LGPL-2.1-or-later

package grpcwire

import (
	"errors"
	"testing"

	projectionv1 "github.com/tao3k/marlin-mygo/gen/marlin/projection/v1"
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
