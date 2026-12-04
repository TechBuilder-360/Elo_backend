package router

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Toflex/directory_v2/cmd/http/runtime"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdminAndPublicGQLRouteSeparation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	basicAuth := func(c *gin.Context) { c.Next() }
	services := &runtime.RegisteredService{}

	registerGQLRoute(engine, basicAuth, services)
	registerAdminGQLRoute(engine, basicAuth, services)

	introspect := func(path string) (queries map[string]bool, mutations map[string]bool) {
		body := map[string]string{
			"query": `{
				__schema {
					queryType { fields { name } }
					mutationType { fields { name } }
				}
			}`,
		}
		raw, err := json.Marshal(body)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)

		var resp struct {
			Data struct {
				Schema struct {
					QueryType struct {
						Fields []struct{ Name string } `json:"fields"`
					} `json:"queryType"`
					MutationType struct {
						Fields []struct{ Name string } `json:"fields"`
					} `json:"mutationType"`
				} `json:"__schema"`
			} `json:"data"`
			Errors []any `json:"errors"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Empty(t, resp.Errors)

		queries = make(map[string]bool)
		for _, f := range resp.Data.Schema.QueryType.Fields {
			queries[f.Name] = true
		}
		mutations = make(map[string]bool)
		for _, f := range resp.Data.Schema.MutationType.Fields {
			mutations[f.Name] = true
		}
		return queries, mutations
	}

	t.Run("public /api does not expose admin schema operations", func(t *testing.T) {
		queries, mutations := introspect("/api")

		assert.True(t, queries["get_invoice"])
		assert.True(t, mutations["generate_invoice"])

		assert.False(t, queries["admin_get_invoice"])
		assert.False(t, queries["admin_get_disputed_invoices"])
		assert.False(t, queries["admin_get_invoices"])
		assert.False(t, mutations["resolve_invoice_dispute_by_admin"])
	})

	t.Run("admin /admin/api exposes only admin schema operations", func(t *testing.T) {
		queries, mutations := introspect("/admin/api")

		assert.True(t, queries["admin_get_invoice"])
		assert.True(t, queries["admin_get_disputed_invoices"])
		assert.True(t, queries["admin_get_invoices"])
		assert.True(t, mutations["resolve_invoice_dispute_by_admin"])

		assert.False(t, queries["get_invoice"])
		assert.False(t, mutations["generate_invoice"])
		assert.False(t, mutations["login"])
	})

	t.Run("old /api/admin route is not mounted", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/admin", bytes.NewReader([]byte(`{}`)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Code)
	})
}
