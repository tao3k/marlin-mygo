// SPDX-FileCopyrightText: 2026 tao3k team and Contributors
//
// SPDX-License-Identifier: Apache-2.0 AND LGPL-2.1-or-later

package mygoshell

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// AitiaFormalOverlayCardView projects one machine-executed Quint 0.33 or Lean 4
// MR05 ephemeral formal overlay card from marlin.projection.v1 (`aitia.formal.overlay`).
type AitiaFormalOverlayCardView struct {
	Tool                      string
	Passed                    bool
	CountermodelVerified      bool
	ProofClean                bool
	StoredInSidecarVault      bool
	ExtendsModel              string
	ItemCount                 int
	ITFCounterexampleCaptured bool
	ITFStepCount              int
	ITFTraceDigest            string
	ArchivedOverlayPath       string
	ArchivedReceiptPath       string
	ArchivedITFPath           string
}

// AitiaFormalRecommendationCardView projects one recommended Deterministic
// Engineering formal model (`aitia.formal.recommendation`).
type AitiaFormalRecommendationCardView struct {
	ModelID   string
	Tool      string
	Library   string
	Rationale string
}

// AitiaReproWitnessCardView projects one concrete reproduction witness card
// evaluated fail-closed by Aitia ASCENT (`aitia.repro.witness`).
type AitiaReproWitnessCardView struct {
	WitnessID        string
	Bucket           string // "confirmed" | "unconfirmed" | "failed-patch" | "g2-dirty-patch"
	ContextDigest    string
	ITFTraceDigest   string
	Title            string
	Summary          string
	ActionAuthorized bool // MUST always be false
}

// AitiaReviewSnapshotView is a strictly read-only, zero-authority snapshot of
// an Aitia FunFlow/ASCENT Coding Review step rendered inside MyGo's Projection
// Inspector workbench (`action_authorized == false`).
type AitiaReviewSnapshotView struct {
	ChoiceStatus             string
	WorldCount               int
	Admissible               bool
	ActionAuthorized         bool // MUST always be false
	HumanDispositionRequired bool
	SharedPrefixCASHit       bool
	ContextDigest            string
	OpenObligations          []string
	FindingsCount            int
	Overlays                 []AitiaFormalOverlayCardView
	Recommendations          []AitiaFormalRecommendationCardView
	ReproWitnesses           []AitiaReproWitnessCardView
}

// Clone returns a deep copy of the immutable review snapshot.
func (r *AitiaReviewSnapshotView) Clone() *AitiaReviewSnapshotView {
	if r == nil {
		return nil
	}
	cp := *r
	cp.OpenObligations = append([]string(nil), r.OpenObligations...)
	cp.Overlays = append([]AitiaFormalOverlayCardView(nil), r.Overlays...)
	cp.Recommendations = append([]AitiaFormalRecommendationCardView(nil), r.Recommendations...)
	cp.ReproWitnesses = append([]AitiaReproWitnessCardView(nil), r.ReproWitnesses...)
	return &cp
}

// CountWitnessesByBucket tallies all four ASCENT concrete repro witness buckets.
func (r *AitiaReviewSnapshotView) CountWitnessesByBucket() (confirmed, unconfirmed, failedPatch, g2Dirty int) {
	if r == nil {
		return 0, 0, 0, 0
	}
	for _, w := range r.ReproWitnesses {
		switch w.Bucket {
		case "confirmed":
			confirmed++
		case "unconfirmed":
			unconfirmed++
		case "failed-patch":
			failedPatch++
		case "g2-dirty-patch":
			g2Dirty++
		}
	}
	return confirmed, unconfirmed, failedPatch, g2Dirty
}

// EvidenceCount returns total projected formal evidence items for tab badge display.
func (r *AitiaReviewSnapshotView) EvidenceCount() int {
	if r == nil {
		return 0
	}
	return len(r.Overlays) + len(r.ReproWitnesses) + len(r.Recommendations)
}

func shortDigestLabel(digest string) string {
	if len(digest) <= 22 {
		return digest
	}
	return digest[:22] + "…"
}

func (p *ProjectionController) renderFormalReviewSurface(
	c *ui.Context,
	t *ui.Theme,
	dt DerivedTheme,
	review *AitiaReviewSnapshotView,
) {
	if review == nil {
		ui.Text(c, "No Aitia formal review snapshot cached yet — run `magit.aitia.review` to inspect MR05 overlays & repro witnesses.").TextColor(t.TextMuted)
		return
	}
	// Fail-closed zero-authority guard inside the native UI renderer.
	if review.ActionAuthorized {
		AppleGlassCard(c, "aitia-review-failclosed", dt, 14, 12, 6, func() {
			ui.Text(c, "FAIL-CLOSED: refused review snapshot with actionAuthorized=true").FontSize(13).FontWeight(700).TextColor(toColor(dt.Danger))
		})
		return
	}
	for _, w := range review.ReproWitnesses {
		if w.ActionAuthorized {
			AppleGlassCard(c, "aitia-witness-failclosed", dt, 14, 12, 6, func() {
				ui.Textf(c, "FAIL-CLOSED: refused witness %s with actionAuthorized=true", w.WitnessID).FontSize(13).FontWeight(700).TextColor(toColor(dt.Danger))
			})
			return
		}
	}

	p.mu.RLock()
	filter := p.reviewWitnessFilter
	onCopy := p.OnCopyText
	onDisposition := p.OnHumanDisposition
	p.mu.RUnlock()
	if filter == "" {
		filter = "all"
	}

	confirmed, unconfirmed, failedPatch, g2Dirty := review.CountWitnessesByBucket()
	nextFilter := filter
	var copyText string
	var dispWitnessID string
	var dispVerdict string

	ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
		// 1. FunFlow / ASCENT Disposition Header Card
		AppleGlassCard(c, "aitia-review-header", dt, 14, 12, 6, func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Textf(c, "Aitia FunFlow Review · %s (worlds=%d)", review.ChoiceStatus, review.WorldCount).
					FontSize(13).FontWeight(700).TextColor(toColor(dt.Ink))
				ui.Spacer(c)
				AppleBadgePill(c, "READ-ONLY · ZERO AUTHORITY", dt.Info, dt)
			})
			obligations := "none"
			if len(review.OpenObligations) > 0 {
				obligations = strings.Join(review.OpenObligations, ", ")
			}
			ui.Textf(c, "admissible=%t · findings=%d · openObligations=[%s] · ctx=%s",
				review.Admissible, review.FindingsCount, obligations, shortDigestLabel(review.ContextDigest)).
				FontSize(12).TextColor(toColor(dt.InkMuted))
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				AppleBadgePill(c, fmt.Sprintf("Confirmed %d", confirmed), dt.Success, dt)
				AppleBadgePill(c, fmt.Sprintf("Unconfirmed %d", unconfirmed), dt.InkMuted, dt)
				AppleBadgePill(c, fmt.Sprintf("Failed Patch %d", failedPatch), dt.Warning, dt)
				AppleBadgePill(c, fmt.Sprintf("G2-Dirty %d", g2Dirty), dt.Danger, dt)
			})
		})

		// 2. Machine-Executed MR05 Overlays & Live Quint ITF Counterexamples
		if len(review.Overlays) > 0 {
			ui.Text(c, "MR05 Formal Overlays & Live Quint ITF Counterexamples").FontSize(12).FontWeight(700).TextColor(toColor(dt.Ink))
			for idx, ov := range review.Overlays {
				ov := ov
				AppleGlassCard(c, fmt.Sprintf("aitia-overlay-%d-%s", idx, ov.Tool), dt, 12, 10, 4, func() {
					ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
						status := "FAILED"
						tone := dt.Danger
						if ov.Passed {
							status = "PASSED"
							tone = dt.Success
						}
						ui.Textf(c, "Formal MR05 Overlay (%s) · %s", ov.Tool, status).FontSize(12).FontWeight(700).TextColor(toColor(dt.Ink))
						ui.Spacer(c)
						AppleBadgePill(c, status, tone, dt)
						if ov.CountermodelVerified {
							AppleBadgePill(c, "@countermodel", dt.Info, dt)
						}
					})
					if ov.ITFCounterexampleCaptured {
						ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Textf(c, "ITF Counterexample (%d steps) · %s", ov.ITFStepCount, shortDigestLabel(ov.ITFTraceDigest)).
								FontSize(12).FontWeight(600).TextColor(toColor(dt.Accent))
							ui.Spacer(c)
							if onCopy != nil && ov.ITFTraceDigest != "" {
								if ApplePillButton(c, fmt.Sprintf("copy-itf-%d", idx), "Copy ITF Digest", BtnGlass, dt, svgIconClipboard, true).Clicked() {
									copyText = ov.ITFTraceDigest
								}
							}
						})
					}
					if ov.ArchivedITFPath != "" {
						ui.Textf(c, "Vault ITF: %s", ov.ArchivedITFPath).FontSize(11).TextColor(toColor(dt.InkMuted))
					} else if ov.ArchivedOverlayPath != "" {
						ui.Textf(c, "Vault Overlay: %s", ov.ArchivedOverlayPath).FontSize(11).TextColor(toColor(dt.InkMuted))
					}
				})
			}
		}

		// 3. Concrete Repro Witnesses (ASCENT 4-Bucket Disposition View)
		if len(review.ReproWitnesses) > 0 {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Textf(c, "Concrete Repro Witnesses (%d)", len(review.ReproWitnesses)).FontSize(12).FontWeight(700).TextColor(toColor(dt.Ink))
				ui.Spacer(c)
				if chosen := AppleSegmentedControl(c, "aitia-witness-filter", []SegmentedItem{
					{ID: "all", Label: fmt.Sprintf("All (%d)", len(review.ReproWitnesses))},
					{ID: "confirmed", Label: fmt.Sprintf("Confirmed (%d)", confirmed)},
					{ID: "blockers", Label: fmt.Sprintf("Blockers (%d)", failedPatch+g2Dirty)},
				}, filter, dt, true); chosen != "" {
					nextFilter = chosen
				}
			})

			for idx, w := range review.ReproWitnesses {
				if filter == "confirmed" && w.Bucket != "confirmed" {
					continue
				}
				if filter == "blockers" && w.Bucket != "failed-patch" && w.Bucket != "g2-dirty-patch" {
					continue
				}
				w := w
				badgeTone := dt.InkMuted
				switch w.Bucket {
				case "confirmed":
					badgeTone = dt.Success
				case "failed-patch":
					badgeTone = dt.Warning
				case "g2-dirty-patch":
					badgeTone = dt.Danger
				}
				AppleGlassCard(c, fmt.Sprintf("aitia-witness-%d-%s", idx, w.WitnessID), dt, 10, 10, 4, func() {
					ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, w.WitnessID).FontSize(12).FontWeight(700).TextColor(toColor(dt.Ink))
						AppleBadgePill(c, strings.ToUpper(w.Bucket), badgeTone, dt)
						ui.Spacer(c)
						if onDisposition != nil && w.Bucket == "confirmed" {
							if ApplePillButton(c, "approve-wit-"+w.WitnessID, "Human Confirm", BtnGlass, dt, nil, true).Clicked() {
								dispWitnessID = w.WitnessID
								dispVerdict = "confirmed-by-human"
							}
						}
					})
					if w.Summary != "" {
						ui.Text(c, w.Summary).FontSize(11).TextColor(toColor(dt.InkMuted))
					}
				})
			}
		}

		// 4. Recommended Deterministic Engineering Formal Models
		if len(review.Recommendations) > 0 {
			ui.Text(c, "Recommended DE Formal Models (ASP Open EDB + Diff)").FontSize(12).FontWeight(700).TextColor(toColor(dt.Ink))
			limit := min(len(review.Recommendations), 6)
			for i := 0; i < limit; i++ {
				rec := review.Recommendations[i]
				ui.Row(c).Padding(6, 10).Radius(8).AlignItems(ui.Center).Gap(8).
					Background(toColor(dt.SurfaceElevated)).Border(1, glassBorderColor(dt)).Children(func() {
					ui.Textf(c, "%s (%s)", rec.ModelID, rec.Tool).FontSize(12).FontWeight(600).TextColor(toColor(dt.Ink))
					ui.Spacer(c)
					ui.Text(c, rec.Rationale).FontSize(11).TextColor(toColor(dt.InkMuted))
				})
			}
		}
	})

	if nextFilter != filter {
		p.mu.Lock()
		p.reviewWitnessFilter = nextFilter
		p.mu.Unlock()
	}
	if copyText != "" && onCopy != nil {
		onCopy(copyText)
	}
	if dispWitnessID != "" && onDisposition != nil {
		onDisposition(dispWitnessID, dispVerdict)
	}
}
