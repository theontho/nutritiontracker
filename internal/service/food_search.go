package service

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/repo"
	"github.com/theontho/nutritiontracker/internal/sources"
)

const (
	// SourceTierWeight is the bm25 penalty per quality tier when re-ranking search candidates.
	SourceTierWeight = 2.0
	// CandidatePool is the initial FTS5 candidate retrieval window.
	CandidatePool = 100
	// MaxCandidatePool is the baseline candidate ceiling before expanding for deep pages.
	MaxCandidatePool = 1000
	// ReferenceTierMax is the highest tier considered measured reference composition data.
	ReferenceTierMax = 3
)

var (
	referenceSources = func() []string {
		out := make([]string, 0, len(sources.FoodSources))
		for _, s := range sources.FoodSources {
			if s.Tier <= ReferenceTierMax {
				out = append(out, s.Code)
			}
		}
		return out
	}()

	unregisteredTier = func() int {
		maxTier := 0
		for _, s := range sources.FoodSources {
			if s.Tier > maxTier {
				maxTier = s.Tier
			}
		}
		return maxTier + 1
	}()
)

// FoodSearchService coordinates FTS5 food search, reference-source retrieval, tier re-ranking, and deduplication.
type FoodSearchService struct {
	repo *repo.FoodRepository
}

func NewFoodSearchService(foodRepo *repo.FoodRepository) *FoodSearchService {
	return &FoodSearchService{repo: foodRepo}
}

// Search searches foods by query with optional source filter, user visibility, and post-dedup pagination.
func (s *FoodSearchService) Search(
	ctx context.Context,
	query string,
	source string,
	userID *int64,
	limit, offset int,
) ([]model.FoodOut, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	sourceFilter := sources.ResolveFilter(source)
	wanted := offset + limit
	ceiling := max(MaxCandidatePool, wanted*4)
	pool := max(CandidatePool, min(ceiling, wanted*3))

	var deduplicated []repo.FoodSearchHit
	for {
		candidates, usedLikeFallback, err := s.searchCandidates(ctx, query, sourceFilter, userID, pool)
		if err != nil {
			return nil, err
		}
		exhausted := len(candidates) < pool

		refCandidates, err := s.referenceCandidates(ctx, query, sourceFilter, userID, pool, usedLikeFallback)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, refCandidates...)

		byID := make(map[int64]repo.FoodSearchHit, len(candidates))
		for _, hit := range candidates {
			byID[hit.ID] = hit
		}
		ranked := make([]repo.FoodSearchHit, 0, len(byID))
		for _, hit := range byID {
			ranked = append(ranked, hit)
		}
		sort.Slice(ranked, func(i, j int) bool {
			return relevanceLess(ranked[i], ranked[j])
		})

		deduplicated = deduplicateHits(ranked)
		if len(deduplicated) >= wanted || exhausted || pool >= ceiling {
			break
		}
		pool = min(ceiling, pool*2)
	}

	if offset >= len(deduplicated) {
		return []model.FoodOut{}, nil
	}
	end := min(offset+limit, len(deduplicated))
	page := make([]model.FoodOut, 0, end-offset)
	for _, hit := range deduplicated[offset:end] {
		page = append(page, hit.FoodOut)
	}
	return page, nil
}

func (s *FoodSearchService) searchCandidates(
	ctx context.Context,
	query string,
	sourceFilter []string,
	userID *int64,
	limit int,
) ([]repo.FoodSearchHit, bool, error) {
	hits, err := s.repo.SearchFTS(ctx, query, sourceFilter, userID, limit, 0)
	if err == nil {
		return hits, false, nil
	}
	// Fall back to LIKE only when FTS5 itself fails (e.g. foods_fts virtual table missing).
	likeHits, likeErr := s.repo.SearchLike(ctx, query, sourceFilter, userID, limit, 0)
	if likeErr != nil {
		return nil, false, err
	}
	return likeHits, true, nil
}

func (s *FoodSearchService) referenceCandidates(
	ctx context.Context,
	query string,
	sourceFilter []string,
	userID *int64,
	limit int,
	useLike bool,
) ([]repo.FoodSearchHit, error) {
	wanted := referenceSources
	if sourceFilter != nil {
		filtered := make([]string, 0, len(sourceFilter))
		for _, code := range sourceFilter {
			if slices.Contains(referenceSources, code) {
				filtered = append(filtered, code)
			}
		}
		wanted = filtered
	}
	if len(wanted) == 0 {
		return nil, nil
	}
	if useLike {
		return s.repo.SearchLike(ctx, query, wanted, userID, limit, 0)
	}
	return s.repo.SearchFTS(ctx, query, wanted, userID, limit, 0)
}

func knownNutrients(n *model.NutrientsPer100) int {
	return n.CountPopulated()
}

func reportedNutrients(n *model.NutrientsPer100) int {
	count := 0
	for _, ptr := range n.FieldPtrs() {
		if *ptr != nil && **ptr > 0 {
			count++
		}
	}
	return count
}

func rankingTier(sourceCode string) int {
	return min(sources.Tier(sourceCode), unregisteredTier)
}

func relevanceLess(a, b repo.FoodSearchHit) bool {
	scoreA := a.Relevance + SourceTierWeight*float64(rankingTier(a.Source))
	scoreB := b.Relevance + SourceTierWeight*float64(rankingTier(b.Source))
	if scoreA != scoreB {
		return scoreA < scoreB
	}
	knownA := knownNutrients(&a.NutrientsPer100)
	knownB := knownNutrients(&b.NutrientsPer100)
	if knownA != knownB {
		return knownA > knownB
	}
	return a.ID < b.ID
}

func qualityBetter(a, b model.FoodOut) bool {
	tierA := sources.Tier(a.Source)
	tierB := sources.Tier(b.Source)
	if tierA != tierB {
		return tierA < tierB
	}
	knownA := knownNutrients(&a.NutrientsPer100)
	knownB := knownNutrients(&b.NutrientsPer100)
	if knownA != knownB {
		return knownA > knownB
	}
	return reportedNutrients(&a.NutrientsPer100) > reportedNutrients(&b.NutrientsPer100)
}

func normalizeFoodName(name string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(name))), " ")
}

func deduplicateHits(hits []repo.FoodSearchHit) []repo.FoodSearchHit {
	seenBarcodes := make(map[string]int, len(hits))
	seenNames := make(map[string]int, len(hits))
	result := make([]repo.FoodSearchHit, 0, len(hits))

	for _, hit := range hits {
		barcode := ""
		if hit.Barcode != nil {
			barcode = *hit.Barcode
		}
		normName := normalizeFoodName(hit.Name)

		dupIdx := -1
		if barcode != "" {
			if idx, ok := seenBarcodes[barcode]; ok {
				dupIdx = idx
			}
		}
		if dupIdx == -1 {
			if idx, ok := seenNames[normName]; ok {
				dupIdx = idx
			}
		}

		if dupIdx >= 0 {
			if qualityBetter(hit.FoodOut, result[dupIdx].FoodOut) {
				result[dupIdx] = hit
			}
			continue
		}

		idx := len(result)
		if barcode != "" {
			seenBarcodes[barcode] = idx
		}
		seenNames[normName] = idx
		result = append(result, hit)
	}
	return result
}
