// SPDX-FileCopyrightText: 2026 tao3k team and Contributors
//
// SPDX-License-Identifier: Apache-2.0 AND LGPL-2.1-or-later

package mygoshell

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/tao3k/marlin-mygo/control/transport"
	"github.com/tao3k/marlin-mygo/engine/shell"
	"github.com/tao3k/marlin-mygo/pkg/schema"
)

func TestProjectionInspectorFormalReviewTabRendersITFAndReproWitnesses(t *testing.T) {
	reg := transport.NewTargetRegistry()
	if err := reg.Register(&projectionTestTarget{meta: transport.TargetMeta{
		ID:          "local-studio",
		DisplayName: "Local Studio",
		TargetKind:  schema.TargetDesktopMacOS,
		Mode:        transport.ModeLocalSidecar,
		Address:     "127.0.0.1:50051",
		Phase:       transport.PhaseReady,
	}}); err != nil {
		t.Fatal(err)
	}
	slots := shell.NewSlotRegistry()
	wb := shell.NewWorkbenchController(slots)
	if err := wb.AdmitSnapshot(schema.UIWorkbenchSnapshot{
		Generation:  1,
		ProfileName: "studio",
		Theme:       StudioDarkPalette(),
		FrameTree:   schema.UIElement{Kind: schema.ElemText, Spans: []schema.UISpan{{Text: "Workspace Main"}}},
	}); err != nil {
		t.Fatal(err)
	}

	itfDigest := "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	proj := NewProjectionController(ProjectionSnapshot{
		FormalReview: &AitiaReviewSnapshotView{
			ChoiceStatus:             "unique-deduction",
			WorldCount:               1,
			Admissible:               false,
			ActionAuthorized:         false,
			HumanDispositionRequired: true,
			ContextDigest:            "sha256:ctx-live-1",
			OpenObligations:          []string{"SWE-083", "SWE-146"},
			FindingsCount:            1,
			Overlays: []AitiaFormalOverlayCardView{
				{
					Tool:                      "quint",
					Passed:                    true,
					CountermodelVerified:      true,
					ProofClean:                true,
					StoredInSidecarVault:      true,
					ExtendsModel:              "mvcc-ssi-write-skew",
					ItemCount:                 2,
					ITFCounterexampleCaptured: true,
					ITFStepCount:              5,
					ITFTraceDigest:            itfDigest,
					ArchivedITFPath:           "/tmp/vault/LedgerRace.qnt.itf.json",
				},
			},
			Recommendations: []AitiaFormalRecommendationCardView{
				{
					ModelID:   "mvcc-ssi-write-skew",
					Tool:      "quint",
					Library:   "@deterministic-engineering/quint-models",
					Rationale: "ASP Open EDB check-then-act / write-skew concurrency hazard (MVCC/SSI)",
				},
			},
			ReproWitnesses: []AitiaReproWitnessCardView{
				{
					WitnessID:        "wit-toctou-confirmed",
					Bucket:           "confirmed",
					ContextDigest:    "sha256:ctx-live-1",
					ITFTraceDigest:   itfDigest,
					Summary:          "base failed, clean patch passed, G2=0",
					ActionAuthorized: false,
				},
				{
					WitnessID:        "wit-toctou-g2-cheat",
					Bucket:           "g2-dirty-patch",
					ContextDigest:    "sha256:ctx-live-1",
					ITFTraceDigest:   itfDigest,
					Summary:          "defensive cheating patch blocked by SWE-083",
					ActionAuthorized: false,
				},
			},
		},
	})

	var copiedDigest string
	var disposedWitness string
	var disposedVerdict string
	proj.OnCopyText = func(text string) { copiedDigest = text }
	proj.OnHumanDisposition = func(witnessID, verdict string) {
		disposedWitness = witnessID
		disposedVerdict = verdict
	}

	app := NewWorkbenchApp(reg, slots, wb)
	app.Projection = proj

	tester := ui.NewTester(app.View, 1280, 900)
	tester.Click("Inspect")
	tester.Frame()
	tester.Click("Formal Review (4)")
	tester.Frame()

	for _, want := range []string{
		"READ-ONLY · ZERO AUTHORITY",
		"ITF Counterexample (5 steps)",
		"wit-toctou-confirmed",
		"wit-toctou-g2-cheat",
		"mvcc-ssi-write-skew (quint)",
	} {
		if !tester.HasText(want) {
			t.Fatalf("expected Formal Review tab to display %q, got %q", want, tester.Texts())
		}
	}

	// Copy ITF digest & trigger explicit human confirmation callback on confirmed witness.
	tester.Click("Copy ITF Digest")
	tester.Frame()
	if copiedDigest != itfDigest {
		t.Fatalf("expected copied ITF digest %q, got %q", itfDigest, copiedDigest)
	}

	tester.Click("Human Confirm")
	tester.Frame()
	if disposedWitness != "wit-toctou-confirmed" || disposedVerdict != "confirmed-by-human" {
		t.Fatalf("expected human disposition callback, got witness=%q verdict=%q", disposedWitness, disposedVerdict)
	}

	// Filter to Blockers (1) -> confirmed witness hides, g2-dirty blocker stays visible.
	tester.Click("Blockers (1)")
	tester.Frame()
	if tester.HasText("wit-toctou-confirmed") {
		t.Fatalf("expected confirmed witness hidden under Blockers filter, got %q", tester.Texts())
	}
	if !tester.HasText("wit-toctou-g2-cheat") {
		t.Fatalf("expected g2-dirty witness visible under Blockers filter, got %q", tester.Texts())
	}

	// Fail-closed UI guard: forging ActionAuthorized=true MUST refuse rendering controls.
	proj.SetSnapshot(ProjectionSnapshot{
		FormalReview: &AitiaReviewSnapshotView{
			ChoiceStatus:     "forged",
			ActionAuthorized: true,
		},
	})
	tester.Frame()
	if !tester.HasText("FAIL-CLOSED: refused review snapshot with actionAuthorized=true") {
		t.Fatalf("expected fail-closed refusal banner, got %q", tester.Texts())
	}
}
