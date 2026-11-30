package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	itemhttp "github.com/AppeiYA/requisition-system/internal/requisition/adapters/in/http/item"
	requisitiondomain "github.com/AppeiYA/requisition-system/internal/requisition/domain"
	"github.com/stretchr/testify/require"
)

func createRequisitionWithRequestedItem(
	t *testing.T,
	fixture *requisitionHTTPFixture,
	name string,
	description string,
) (requisitionID string, requestedItemID string) {
	t.Helper()

	payload := fixture.payload()
	payload["lines"] = []map[string]any{
		{
			"requested_item": map[string]any{
				"name":        name,
				"category_id": fixture.Category,
				"description": description,
			},
			"quantity":              1,
			"estimated_unit_amount": 1000,
		},
	}

	recorder := performRequisitionRequest(
		t,
		fixture.Requisition.Router,
		http.MethodPost,
		"/api/v1/requisitions",
		fixture.UserToken,
		payload,
	)
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	var created struct {
		ID    string `json:"id"`
		Lines []struct {
			RequestedItemID string `json:"requested_item_id"`
		} `json:"lines"`
	}
	decodeRequisitionEnvelope(t, recorder, &created)
	require.Len(t, created.Lines, 1)
	require.NotEmpty(t, created.Lines[0].RequestedItemID)
	return created.ID, created.Lines[0].RequestedItemID
}

func listUnreviewedRequestedItems(
	t *testing.T,
	fixture *requisitionHTTPFixture,
) []itemhttp.RequestedItemResponse {
	t.Helper()

	recorder := performRequisitionRequest(
		t,
		fixture.Requisition.Router,
		http.MethodGet,
		"/api/v1/items/requested/unreviewed?limit=100",
		fixture.AdminToken,
		nil,
	)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var envelope struct {
		Success bool                             `json:"success"`
		Data    []itemhttp.RequestedItemResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope), recorder.Body.String())
	require.True(t, envelope.Success)
	return envelope.Data
}

func TestRequestedItemPromoteHandler(t *testing.T) {
	fixture := setupRequisitionHTTPFixture(t)

	_, requestedItemID := createRequisitionWithRequestedItem(
		t,
		fixture,
		"Standing desk",
		"Adjustable standing desk",
	)

	unreviewed := listUnreviewedRequestedItems(t, fixture)
	require.Len(t, unreviewed, 1)
	require.Equal(t, requestedItemID, unreviewed[0].ID)

	recorder := performRequisitionRequest(
		t,
		fixture.Requisition.Router,
		http.MethodPost,
		"/api/v1/items/requested/"+requestedItemID+"/promote",
		fixture.AdminToken,
		map[string]any{"unit_cost": 125000},
	)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	unreviewed = listUnreviewedRequestedItems(t, fixture)
	require.Empty(t, unreviewed)

	promoted, err := fixture.Requisition.RequestedItemRepository.GetRequestedItemByID(
		context.Background(),
		requestedItemID,
	)
	require.NoError(t, err)
	require.Equal(t, requisitiondomain.RequestedItemPromoted, promoted.ReviewStatus())
	require.NotEmpty(t, promoted.PromotedItemID())

	item, err := fixture.Requisition.ItemRepository.GetItemByID(
		context.Background(),
		promoted.PromotedItemID(),
	)
	require.NoError(t, err)
	require.Equal(t, "Standing desk", item.Name().Value())
	require.Equal(t, "Adjustable standing desk", item.Description().Value())
	require.Equal(t, fixture.Category, item.CategoryID())
	require.Equal(t, int64(12500000), item.UnitCost().Amount())
}

func TestUnreviewedRequestedItemsAreListedInCreationOrder(t *testing.T) {
	fixture := setupRequisitionHTTPFixture(t)

	names := []string{"First request", "Second request", "Third request"}
	ids := make([]string, 0, len(names))
	for _, name := range names {
		_, requestedItemID := createRequisitionWithRequestedItem(
			t,
			fixture,
			name,
			name+" description",
		)
		ids = append(ids, requestedItemID)
	}

	unreviewed := listUnreviewedRequestedItems(t, fixture)
	require.Len(t, unreviewed, len(ids))
	for index, id := range ids {
		require.Equal(t, id, unreviewed[index].ID, "requested item at index %d", index)
		require.Equal(t, names[index], unreviewed[index].Name)
	}
}
