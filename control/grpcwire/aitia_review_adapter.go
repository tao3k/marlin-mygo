// SPDX-FileCopyrightText: 2026 tao3k team and Contributors
//
// SPDX-License-Identifier: Apache-2.0 AND LGPL-2.1-or-later

package grpcwire

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	projectionv1 "github.com/tao3k/marlin-mygo/gen/marlin/projection/v1"
	uiv1 "github.com/tao3k/marlin-mygo/gen/marlin/ui/v1"
	"github.com/tao3k/marlin-mygo/runtime/mygoshell"
)

const maxProjectedAitiaReviewRecords = 512

var (
	// ErrAitiaZeroAuthorityViolation is returned fail-closed whenever an
	// `aitia.review.step` or `aitia.repro.witness` record fails to certify
	// `action_authorized == "false"`.
	ErrAitiaZeroAuthorityViolation = errors.New("grpcwire: aitia review record violated fail-closed action_authorized=false invariant")

	// ErrAitiaMissingReviewStep indicates no `aitia.review.step` anchor record
	// was present in the queried Evidence projection.
	ErrAitiaMissingReviewStep = errors.New("grpcwire: no aitia.review.step record present in projection response")

	// ErrAitiaInvalidWitnessBucket rejects unrecognized ASCENT repro witness buckets.
	ErrAitiaInvalidWitnessBucket = errors.New("grpcwire: unrecognized aitia.repro.witness bucket")
)

// QueryAitiaReviewSnapshot queries `marlin.projection.v1.ProjectionQueryService`
// on the Evidence surface for `magit.aitia-review` and projects the returned
// `GraphRecordView` cards into a strictly read-only `mygoshell.AitiaReviewSnapshotView`.
func QueryAitiaReviewSnapshot(
	ctx context.Context,
	target *Target,
	projectID string,
	repoArg string,
) (*mygoshell.AitiaReviewSnapshotView, error) {
	if target == nil || target.Projection() == nil {
		return nil, errors.New("grpcwire: nil projection target for aitia review query")
	}
	if strings.TrimSpace(projectID) == "" {
		projectID = "default"
	}
	query := "magit.aitia-review"
	if trimmed := strings.TrimSpace(repoArg); trimmed != "" {
		query = query + " " + trimmed
	}
	resp, err := target.Projection().QueryProjectGraph(ctx, &projectionv1.QueryProjectGraphRequest{
		ProjectId: projectID,
		Surfaces: []projectionv1.GraphVisibleSurface{
			projectionv1.GraphVisibleSurface_GRAPH_VISIBLE_SURFACE_EVIDENCE,
		},
		SecretVisibility: projectionv1.SecretVisibility_SECRET_VISIBILITY_DENIED,
		Query:            query,
	})
	if err != nil {
		return nil, fmt.Errorf("grpcwire: query magit.aitia-review failed: %w", err)
	}
	return ProjectAitiaReviewRecords(resp.GetRecords())
}

// RefreshProjectionAitiaReview fetches the latest fail-closed Aitia Formal Review
// snapshot from `ProjectionQueryService` and publishes it into `ctrl` without
// disturbing live GraphNodes, DiffFiles, or Processes surfaces.
func RefreshProjectionAitiaReview(
	ctx context.Context,
	target *Target,
	projectID string,
	repoArg string,
	ctrl *mygoshell.ProjectionController,
) (*mygoshell.AitiaReviewSnapshotView, error) {
	snap, err := QueryAitiaReviewSnapshot(ctx, target, projectID, repoArg)
	if err != nil {
		return nil, err
	}
	if ctrl != nil {
		ctrl.SetFormalReview(snap)
	}
	return snap, nil
}

// RecordHumanWitnessDisposition persists an explicit human disposition on a
// confirmed concrete repro witness through `UiWorkbenchService.DispatchUiEvent`
// (`magit.audit.record <witnessID>|human|<verdict>|<rationale>`).
func RecordHumanWitnessDisposition(
	ctx context.Context,
	target *Target,
	sessionID string,
	witnessID string,
	verdict string,
	rationale string,
) error {
	if target == nil || target.UI() == nil {
		return errors.New("grpcwire: nil UI target for human witness disposition")
	}
	cleanWitness, err := sanitizeAuditPipeField(witnessID, "witnessID")
	if err != nil {
		return err
	}
	cleanVerdict, err := sanitizeAuditPipeField(verdict, "verdict")
	if err != nil {
		return err
	}
	cleanRationale, err := sanitizeAuditPipeField(rationale, "rationale")
	if err != nil {
		return err
	}
	if strings.TrimSpace(sessionID) == "" {
		sessionID = "default"
	}
	cmd := fmt.Sprintf("magit.audit.record %s|human|%s|%s", cleanWitness, cleanVerdict, cleanRationale)
	if _, err := target.UI().DispatchUiEvent(ctx, &uiv1.DispatchUiEventRequest{
		SessionId: sessionID,
		Event: &uiv1.DispatchUiEventRequest_RecordCommand{
			RecordCommand: cmd,
		},
	}); err != nil {
		return fmt.Errorf("grpcwire: dispatch human witness disposition failed: %w", err)
	}
	return nil
}

func sanitizeAuditPipeField(raw string, label string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 256 {
		return "", fmt.Errorf("grpcwire: invalid %s length", label)
	}
	if strings.ContainsAny(trimmed, "|\n\r\x00") {
		return "", fmt.Errorf("grpcwire: forbidden delimiter character in %s", label)
	}
	return trimmed, nil
}

// ProjectAitiaReviewRecords decodes `aitia.review.step`, `aitia.formal.overlay`,
// `aitia.formal.recommendation`, and `aitia.repro.witness` GraphRecordView rows
// into a fail-closed, zero-authority `mygoshell.AitiaReviewSnapshotView`.
func ProjectAitiaReviewRecords(records []*projectionv1.GraphRecordView) (*mygoshell.AitiaReviewSnapshotView, error) {
	if len(records) > maxProjectedAitiaReviewRecords {
		return nil, fmt.Errorf("grpcwire: aitia review projection exceeded bounded limit (%d > %d)", len(records), maxProjectedAitiaReviewRecords)
	}
	var snap *mygoshell.AitiaReviewSnapshotView
	var overlays []mygoshell.AitiaFormalOverlayCardView
	var recs []mygoshell.AitiaFormalRecommendationCardView
	var witnesses []mygoshell.AitiaReproWitnessCardView

	for _, rec := range records {
		if rec == nil {
			continue
		}
		facets := rec.GetFacets()
		switch rec.GetKind() {
		case "aitia.review.step":
			if facets["action_authorized"] != "false" {
				return nil, fmt.Errorf("%w: record=%s got=%q", ErrAitiaZeroAuthorityViolation, rec.GetRecordId(), facets["action_authorized"])
			}
			worldCount, err := parseNonNegFacetInt(facets, "world_count")
			if err != nil {
				return nil, err
			}
			findingsCount, err := parseNonNegFacetInt(facets, "findings_count")
			if err != nil {
				return nil, err
			}
			snap = &mygoshell.AitiaReviewSnapshotView{
				ChoiceStatus:             facets["choice_status"],
				WorldCount:               worldCount,
				Admissible:               facets["admissible"] == "true",
				ActionAuthorized:         false,
				HumanDispositionRequired: facets["human_disposition_required"] != "false",
				SharedPrefixCASHit:       facets["shared_prefix_cas_hit"] == "true",
				ContextDigest:            facets["context_digest"],
				OpenObligations:          splitCSVFacet(facets["open_obligations"]),
				FindingsCount:            findingsCount,
			}

		case "aitia.formal.overlay":
			itemCount, err := parseNonNegFacetInt(facets, "item_count")
			if err != nil {
				return nil, err
			}
			itfStepCount, err := parseNonNegFacetInt(facets, "itf_step_count")
			if err != nil {
				return nil, err
			}
			overlays = append(overlays, mygoshell.AitiaFormalOverlayCardView{
				Tool:                      facets["tool"],
				Passed:                    facets["passed"] == "true",
				CountermodelVerified:      facets["countermodel_verified"] == "true",
				ProofClean:                facets["proof_clean"] == "true",
				StoredInSidecarVault:      facets["stored_in_sidecar_vault"] == "true",
				ExtendsModel:              facets["extends_model"],
				ItemCount:                 itemCount,
				ITFCounterexampleCaptured: facets["itf_counterexample_captured"] == "true",
				ITFStepCount:              itfStepCount,
				ITFTraceDigest:            facets["itf_trace_digest"],
				ArchivedOverlayPath:       facets["archived_overlay_path"],
				ArchivedReceiptPath:       facets["archived_receipt_path"],
				ArchivedITFPath:           facets["archived_itf_path"],
			})

		case "aitia.formal.recommendation":
			recs = append(recs, mygoshell.AitiaFormalRecommendationCardView{
				ModelID:   facets["model_id"],
				Tool:      facets["tool"],
				Library:   facets["library"],
				Rationale: rec.GetSummary(),
			})

		case "aitia.repro.witness":
			if facets["action_authorized"] != "false" {
				return nil, fmt.Errorf("%w: witness=%s got=%q", ErrAitiaZeroAuthorityViolation, rec.GetRecordId(), facets["action_authorized"])
			}
			bucket := facets["bucket"]
			if !isValidReproWitnessBucket(bucket) {
				return nil, fmt.Errorf("%w: witness=%s bucket=%q", ErrAitiaInvalidWitnessBucket, facets["witness_id"], bucket)
			}
			witnesses = append(witnesses, mygoshell.AitiaReproWitnessCardView{
				WitnessID:        facets["witness_id"],
				Bucket:           bucket,
				ContextDigest:    facets["context_digest"],
				ITFTraceDigest:   facets["itf_trace_digest"],
				Title:            rec.GetTitle(),
				Summary:          rec.GetSummary(),
				ActionAuthorized: false,
			})
		}
	}

	if snap == nil {
		return nil, ErrAitiaMissingReviewStep
	}
	snap.Overlays = overlays
	snap.Recommendations = recs
	snap.ReproWitnesses = witnesses
	return snap, nil
}

func isValidReproWitnessBucket(bucket string) bool {
	switch bucket {
	case "confirmed", "unconfirmed", "failed-patch", "g2-dirty-patch":
		return true
	default:
		return false
	}
}

func splitCSVFacet(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseNonNegFacetInt(facets map[string]string, key string) (int, error) {
	raw, ok := facets[key]
	if !ok || strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 0 {
		return 0, fmt.Errorf("grpcwire: invalid non-negative integer facet %q=%q", key, raw)
	}
	return n, nil
}
