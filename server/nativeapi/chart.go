package nativeapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/deluan/rest"
	"github.com/go-chi/chi/v5"
	"github.com/navidrome/navidrome/db/sqlb"
	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/model/request"
)

func (api *Router) addChartRoute(r chi.Router) {
	r.Get("/chart", api.chartHandler)
}

func (api *Router) chartHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	opts, err := parseChartOptions(r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if opts.Scope == model.ChartScopePersonal {
		user, ok := request.UserFrom(ctx)
		if !ok {
			http.Error(w, "authentication required for personal scope", http.StatusUnauthorized)
			return
		}
		opts.UserID = user.ID
	}

	chart, err := api.ds.Scrobble().GetChart(ctx, *opts)
	if err != nil {
		log.Error(ctx, "Error fetching scrobble history", "scope", opts.Scope, err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	ingestedChart, err := ingestChartEntries(ctx, api.ds.MediaFile(), chart)
	if err := rest.RespondWithJSON(w, http.StatusOK, ingestedChart); err != nil {
		log.Error(ctx, "Error writing response", err)
	}
}

func ingestChartEntries(ctx context.Context, mediaFileRepo model.MediaFileRepository, chart []model.ChartEntry) ([]model.ChartEntry, error) {
	topIDs := make([]string, 0, len(chart))
	for _, entry := range chart {
		topIDs = append(topIDs, entry.Song.ID)
	}
	
	mediaFiles, err := mediaFileRepo.GetAll(ctx, model.QueryOptions{
		Filters: sqlb.Eq{"media_file.id": topIDs},
	})
	if err != nil {
		return nil, err
	}

	mfByID := make(map[string]model.MediaFile, len(mediaFiles))
	for _, mf := range mediaFiles {
		mfByID[mf.ID] = mf
	}

	for idx := range len(chart) {
		mf, ok := mfByID[chart[idx].Song.ID]
		if !ok {
			continue
		}
		chart[idx].Song = mf
	}

	return chart, nil
}

func parseChartOptions(q url.Values) (*model.ChartOptions, error) {
	limitStr := q.Get("limit")
	if limitStr == "" {
		return nil, fmt.Errorf("limit is required")
	}
	limit, err := strconv.Atoi(limitStr)
	if err != nil {
		return nil, fmt.Errorf("limit must be an integer")
	}
	if limit < 1 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}

	scope := model.ChartScope(q.Get("scope"))
	switch scope {
	case model.ChartScopeCommunity, model.ChartScopePersonal:
	default:
		return nil, fmt.Errorf("scope must be one of 'community', 'personal'")
	}

	yearStr := q.Get("year")
	if yearStr == "" {
		return nil, fmt.Errorf("year is required")
	}
	year, err := strconv.Atoi(yearStr)
	if err != nil || year < 1 {
		return nil, fmt.Errorf("year must be a valid positive integer")
	}

	monthStr := q.Get("month")
	weekStr := q.Get("week")

	switch {
	case monthStr != "" && weekStr != "":
		return nil, fmt.Errorf("specify only one of 'month' or 'week', not both")

	case monthStr != "":
		month, err := strconv.Atoi(monthStr)
		if err != nil || month < 1 || month > 12 {
			return nil, fmt.Errorf("month must be between 1 and 12")
		}
		return &model.ChartOptions{Limit: limit, Scope: scope, Year: year, Month: month}, nil

	case weekStr != "":
		week, err := strconv.Atoi(weekStr)
		if err != nil || week < 1 || week > 53 {
			return nil, fmt.Errorf("week must be between 1 and 53")
		}
		return &model.ChartOptions{Limit: limit, Scope: scope, Year: year, Week: week}, nil

	default:
		return &model.ChartOptions{Limit: limit, Scope: scope, Year: year}, nil
	}
}
