//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// View represents a CloudZero View.
type View struct {
	ID                          string              `json:"id"`
	Name                        string              `json:"name"`
	Description                 *string             `json:"description"`
	PrincipalDimension          string              `json:"principal_dimension"`
	SecondaryDimension          *string             `json:"secondary_dimension"`
	AdditionalGroupByDimensions []string            `json:"additional_group_by_dimensions"`
	Filter                      map[string][]string `json:"filter"`
	Dimensions                  []string            `json:"dimensions"`
	ExcludedDimensions          []string            `json:"excluded_dimensions"`
	CostTypes                   []string            `json:"cost_types"`
	PrimaryCostType             *string             `json:"primary_cost_type"`
	Granularity                 *string             `json:"granularity"`
	TimeRange                   *ViewTimeRange      `json:"time_range"`
	ChartType                   *string             `json:"chart_type"`
	SeriesCount                 *int64              `json:"series_count"`
	Connections                 ViewConnections     `json:"connections"`
	// Nil when the API could not read the settings; that means unknown, not the default.
	Notifications *ViewNotifications `json:"notifications"`
	LastUpdated   string             `json:"last_updated,omitempty"`
	LastEdited    string             `json:"last_edited,omitempty"`
}

type ViewConnections struct {
	Email *ViewConnectionsEmail  `json:"email,omitempty"`
	Slack []ViewConnectionsSlack `json:"slack,omitempty"`
}

type ViewConnectionsEmail struct {
	Addresses            []string `json:"addresses,omitempty"`
	IncludeAllOrganizers bool     `json:"include_all_organizers,omitempty"`
}

type ViewConnectionsSlack struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// ViewTimeRange is one of three forms: rolling (Unit and Value), fixed (Start, optional End), or calendar (Anchor).
type ViewTimeRange struct {
	Unit   *string `json:"unit,omitempty"`
	Value  *int64  `json:"value,omitempty"`
	Start  *string `json:"start,omitempty"`
	End    *string `json:"end,omitempty"`
	Anchor *string `json:"anchor,omitempty"`
}

type ViewNotifications struct {
	Weekly  *bool `json:"weekly,omitempty"`
	Monthly *bool `json:"monthly,omitempty"`
}

type CreateViewRequest struct {
	Name                        string              `json:"name"`
	Description                 *string             `json:"description,omitempty"`
	PrincipalDimension          string              `json:"principal_dimension"`
	SecondaryDimension          *string             `json:"secondary_dimension,omitempty"`
	AdditionalGroupByDimensions []string            `json:"additional_group_by_dimensions,omitempty"`
	Filter                      map[string][]string `json:"filter"`
	Dimensions                  []string            `json:"dimensions,omitempty"`
	ExcludedDimensions          []string            `json:"excluded_dimensions,omitempty"`
	CostTypes                   []string            `json:"cost_types,omitempty"`
	PrimaryCostType             *string             `json:"primary_cost_type,omitempty"`
	Granularity                 *string             `json:"granularity,omitempty"`
	TimeRange                   *ViewTimeRange      `json:"time_range,omitempty"`
	ChartType                   *string             `json:"chart_type,omitempty"`
	SeriesCount                 *int64              `json:"series_count,omitempty"`
	Connections                 ViewConnections     `json:"connections"`
	Notifications               *ViewNotifications  `json:"notifications,omitempty"`
}

// UpdateViewRequest carries the whole managed view. The API leaves an omitted field unchanged and
// clears one sent as null, so the optional settings have no omitempty and a nil value is sent as null.
// Notifications is the exception: it is omitted when nil so unset flags keep their current value.
type UpdateViewRequest struct {
	Name                        string              `json:"name"`
	Description                 *string             `json:"description"`
	PrincipalDimension          string              `json:"principal_dimension"`
	SecondaryDimension          *string             `json:"secondary_dimension"`
	AdditionalGroupByDimensions []string            `json:"additional_group_by_dimensions"`
	Filter                      map[string][]string `json:"filter"`
	Dimensions                  []string            `json:"dimensions"`
	ExcludedDimensions          []string            `json:"excluded_dimensions"`
	CostTypes                   []string            `json:"cost_types"`
	PrimaryCostType             *string             `json:"primary_cost_type"`
	Granularity                 *string             `json:"granularity"`
	TimeRange                   *ViewTimeRange      `json:"time_range"`
	ChartType                   *string             `json:"chart_type"`
	SeriesCount                 *int64              `json:"series_count"`
	Connections                 ViewConnections     `json:"connections"`
	Notifications               *ViewNotifications  `json:"notifications,omitempty"`
}

// A 2xx whose body is not a view would otherwise decode to an empty View and be stored as one.
func checkView(view *View, err error) (*View, error) {
	if err != nil {
		return nil, err
	}
	if view.ID == "" {
		return nil, errors.New("the API response did not include a view")
	}
	return view, nil
}

func (c *Client) CreateView(ctx context.Context, req CreateViewRequest) (*View, error) {
	var view View
	err := c.do(ctx, http.MethodPost, "/v2/views", req, &view)
	return checkView(&view, err)
}

func (c *Client) GetView(ctx context.Context, id string) (*View, error) {
	var resp struct {
		View View `json:"view"`
	}
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/v2/views/%s", id), nil, &resp)
	return checkView(&resp.View, err)
}

func (c *Client) UpdateView(ctx context.Context, id string, req UpdateViewRequest) (*View, error) {
	var view View
	err := c.do(ctx, http.MethodPatch, fmt.Sprintf("/v2/views/%s", id), req, &view)
	return checkView(&view, err)
}

func (c *Client) DeleteView(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/v2/views/%s", id), nil, nil)
}

func (c *Client) ListViews(ctx context.Context) ([]View, error) {
	return Paginate(ctx, func(ctx context.Context, cursor string) ([]View, string, error) {
		p := "/v2/views"
		if cursor != "" {
			p += "?cursor=" + cursor
		}
		var resp struct {
			Views      []View `json:"views"`
			Pagination struct {
				Cursor struct {
					NextCursor string `json:"next_cursor"`
				} `json:"cursor"`
			} `json:"pagination"`
		}
		err := c.do(ctx, http.MethodGet, p, nil, &resp)
		return resp.Views, resp.Pagination.Cursor.NextCursor, err
	})
}
