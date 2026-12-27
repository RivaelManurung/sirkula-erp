package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestRound3TopbarDetailAndSearch(t *testing.T) {
	env := setupEnterpriseEnv(t, "round3", 54392)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	ctx := context.Background()

	// Create supporting master records
	uom := testPostCreated(t, env, "/api/uoms", map[string]any{"code": "PCS3", "name": "Pieces 3"}, admin)
	uomID := uom["id"].(string)

	itemA := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "R3-KOPI-01", "name": "Biji Kopi Arabika R3", "itemType": "stock", "baseUomId": uomID, "brand": "Sirkula",
	}, admin)
	itemAID := itemA["id"].(string)

	itemB := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "R3-TEH-02", "name": "Daun Teh Hijau R3", "itemType": "stock", "baseUomId": uomID,
	}, admin)
	itemBID := itemB["id"].(string)

	cust := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "PEL-R3-01", "name": "Pelanggan Kopi R3", "isCustomer": true, "branchId": "branch-jkt",
	}, admin)
	custID := cust["id"].(string)

	sup := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "SUP-R3-01", "name": "Pemasok Biji R3", "isSupplier": true, "branchId": "branch-jkt",
	}, admin)
	supID := sup["id"].(string)

	// Users for permission & branch isolation checks
	auditor := testCreateUser(t, env, admin, "Auditor R3", "auditor.r3@sirkula.local", "PassAman123!", []string{"role-auditor"}, []string{"branch-jkt"})
	gudangSby := testCreateUser(t, env, admin, "Gudang SBY R3", "gudang.sby.r3@sirkula.local", "PassAman123!", []string{"role-gudang"}, []string{"branch-sby"})

	// Update itemA to produce an audit_log entry with before/after diff
	updRec := doCoreReq(t, env.router, http.MethodPut, "/api/items/"+itemAID, map[string]any{
		"name": "Biji Kopi Arabika Premium R3",
	}, admin, nil)
	if updRec.Code != http.StatusOK {
		t.Fatalf("update itemA: %d %s", updRec.Code, updRec.Body.String())
	}

	// Inject a sensitive field inside an audit_log row for itemA to verify read-side redaction too
	conn, err := pgx.Connect(ctx, env.appConn)
	if err != nil {
		t.Fatalf("connect appConn: %v", err)
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, actor_email, action, entity, entity_id, branch_id, before, after, reason)
		VALUES ('aud-r3-secret', NULL, 'sys@local', 'update', 'item', $1, NULL,
		        '{"name":"Old","password_hash":"$2a$secret_old","nik_enc":"ENC_OLD"}'::jsonb,
		        '{"name":"New","password_hash":"$2a$secret_new","nik_enc":"ENC_NEW"}'::jsonb,
		        'uji redaksi')
	`, itemAID)
	if err != nil {
		t.Fatalf("insert audit_log: %v", err)
	}

	// 1. Document history with actorName, changes diff, and secret redaction
	t.Run("HistoryWithChangesAndRedaction", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/history/item/"+itemAID, nil, auditor, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("history auditor: %d %s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, secret := range []string{"$2a$secret_old", "$2a$secret_new", "ENC_OLD", "ENC_NEW"} {
			if strings.Contains(body, secret) {
				t.Fatalf("secret %q leaked in history response: %s", secret, body)
			}
		}
		if !strings.Contains(body, `"changes"`) || !strings.Contains(body, `"actorName"`) {
			t.Fatalf("expected changes and actorName in history response: %s", body)
		}

		// User without audit_log:view still gets action list but no before/after/changes/ip
		recNoAud := doCoreReq(t, env.router, http.MethodGet, "/api/history/item/"+itemAID, nil, gudangSby, nil)
		if recNoAud.Code != http.StatusOK {
			t.Fatalf("history gudang: %d %s", recNoAud.Code, recNoAud.Body.String())
		}
		noAudBody := recNoAud.Body.String()
		if strings.Contains(noAudBody, `"after":{`) || strings.Contains(noAudBody, `"changes":[`) {
			t.Fatalf("non-auditor must not receive before/after/changes: %s", noAudBody)
		}
	})

	// 2. Tags CRUD, single & bulk assign, delete, and permission isolation
	t.Run("TagsCRUDAndBulkAssign", func(t *testing.T) {
		assignRec := doCoreReq(t, env.router, http.MethodPost, "/api/tags/assign", map[string]any{
			"entity":    "item",
			"entityIds": []string{itemAID, itemBID},
			"tagName":   "Prioritas R3",
			"color":     "#2563eb",
		}, admin, nil)
		if assignRec.Code != http.StatusOK {
			t.Fatalf("bulk assign tag: %d %s", assignRec.Code, assignRec.Body.String())
		}

		var assignResp struct {
			Data struct {
				Tag struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"tag"`
				Assigned int `json:"assigned"`
			} `json:"data"`
		}
		if err := json.Unmarshal(assignRec.Body.Bytes(), &assignResp); err != nil {
			t.Fatal(err)
		}
		if assignResp.Data.Assigned != 2 || assignResp.Data.Tag.ID == "" {
			t.Fatalf("unexpected assign resp: %+v", assignResp.Data)
		}

		listTags := doCoreReq(t, env.router, http.MethodGet, "/api/tags?q=Prioritas", nil, admin, nil)
		if listTags.Code != http.StatusOK || !strings.Contains(listTags.Body.String(), "Prioritas R3") {
			t.Fatalf("list tags: %d %s", listTags.Code, listTags.Body.String())
		}

		itemTags := doCoreReq(t, env.router, http.MethodGet, "/api/tags/assignments?entity=item&entityId="+itemAID, nil, admin, nil)
		if itemTags.Code != http.StatusOK || !strings.Contains(itemTags.Body.String(), "Prioritas R3") {
			t.Fatalf("item tags: %d %s", itemTags.Code, itemTags.Body.String())
		}

		// User from SBY cannot tag a JKT party
		denied := doCoreReq(t, env.router, http.MethodPost, "/api/tags/assign", map[string]any{
			"entity":   "party",
			"entityId": custID,
			"tagName":  "Liar",
		}, gudangSby, nil)
		if denied.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for cross-branch tag assign, got %d %s", denied.Code, denied.Body.String())
		}

		// Detach tag from itemB
		delRec := doCoreReq(t, env.router, http.MethodDelete, "/api/tags/assign?entity=item&entityId="+itemBID+"&tagId="+assignResp.Data.Tag.ID, nil, admin, nil)
		if delRec.Code != http.StatusOK {
			t.Fatalf("delete tag link: %d %s", delRec.Code, delRec.Body.String())
		}
	})

	// 3. Batch doc-meta (commentCount, attachmentCount, assignmentCount, tags, updatedAt)
	t.Run("DocMetaBatch", func(t *testing.T) {
		cmtRec := doCoreReq(t, env.router, http.MethodPost, "/api/comments", map[string]any{
			"entity":   "item",
			"entityId": itemAID,
			"body":     "Komentar uji R3",
		}, admin, nil)
		if cmtRec.Code != http.StatusCreated {
			t.Fatalf("create comment: %d %s", cmtRec.Code, cmtRec.Body.String())
		}

		metaRec := doCoreReq(t, env.router, http.MethodGet, "/api/doc-meta?entity=item&ids="+itemAID+","+itemBID, nil, admin, nil)
		if metaRec.Code != http.StatusOK {
			t.Fatalf("doc-meta: %d %s", metaRec.Code, metaRec.Body.String())
		}
		var metaResp struct {
			Data map[string]struct {
				CommentCount int `json:"commentCount"`
				Tags         []struct {
					Name string `json:"name"`
				} `json:"tags"`
			} `json:"data"`
		}
		if err := json.Unmarshal(metaRec.Body.Bytes(), &metaResp); err != nil {
			t.Fatal(err)
		}
		if metaResp.Data[itemAID].CommentCount != 1 {
			t.Fatalf("expected 1 comment for itemA, got %+v", metaResp.Data[itemAID])
		}
		if len(metaResp.Data[itemAID].Tags) != 1 || metaResp.Data[itemAID].Tags[0].Name != "Prioritas R3" {
			t.Fatalf("expected tag Prioritas R3 on itemA, got %+v", metaResp.Data[itemAID].Tags)
		}
		if len(metaResp.Data[itemBID].Tags) != 0 {
			t.Fatalf("expected 0 tags on itemB after delete, got %+v", metaResp.Data[itemBID].Tags)
		}

		// Cross-branch party ID omitted for SBY user
		partyMeta := doCoreReq(t, env.router, http.MethodGet, "/api/doc-meta?entity=party&ids="+custID, nil, gudangSby, nil)
		if partyMeta.Code != http.StatusOK && partyMeta.Code != http.StatusForbidden {
			t.Fatalf("unexpected party doc-meta status: %d %s", partyMeta.Code, partyMeta.Body.String())
		}
		if strings.Contains(partyMeta.Body.String(), custID) {
			t.Fatalf("cross-branch party ID leaked in doc-meta: %s", partyMeta.Body.String())
		}
	})

	// 4. Related documents by entity
	t.Run("RelatedDocumentsByEntity", func(t *testing.T) {
		relItem := doCoreReq(t, env.router, http.MethodGet, "/api/related-documents?entity=item&entityId="+itemAID, nil, admin, nil)
		if relItem.Code != http.StatusOK {
			t.Fatalf("related item: %d %s", relItem.Code, relItem.Body.String())
		}
		if !strings.Contains(relItem.Body.String(), `"groups"`) {
			t.Fatalf("expected groups in related-documents: %s", relItem.Body.String())
		}

		relParty := doCoreReq(t, env.router, http.MethodGet, "/api/related-documents?entity=party&entityId="+supID, nil, admin, nil)
		if relParty.Code != http.StatusOK {
			t.Fatalf("related party: %d %s", relParty.Code, relParty.Body.String())
		}

		// Cross-branch denied
		relDenied := doCoreReq(t, env.router, http.MethodGet, "/api/related-documents?entity=party&entityId="+custID, nil, gudangSby, nil)
		if relDenied.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for cross-branch related-documents, got %d %s", relDenied.Code, relDenied.Body.String())
		}
	})

	// 5. Cross-entity global search (Cmd+K)
	t.Run("GlobalSearch", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/search?q=Kopi&types=item,party&limit=5", nil, admin, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("global search: %d %s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if !strings.Contains(body, "R3-KOPI-01") || !strings.Contains(body, "PEL-R3-01") {
			t.Fatalf("expected item and party hits in global search: %s", body)
		}

		// SBY user must not see JKT party in global search
		recSby := doCoreReq(t, env.router, http.MethodGet, "/api/search?q=Kopi&types=party", nil, gudangSby, nil)
		if recSby.Code != http.StatusOK {
			t.Fatalf("global search sby: %d %s", recSby.Code, recSby.Body.String())
		}
		if strings.Contains(recSby.Body.String(), "PEL-R3-01") {
			t.Fatalf("JKT party leaked in SBY global search: %s", recSby.Body.String())
		}
	})

	// 6. Filter operators & sorting on paginated list endpoints
	t.Run("ListFilterOperatorsAndSorting", func(t *testing.T) {
		f := url.QueryEscape(`[{"field":"sku","op":"contains","value":"R3-"},{"field":"brand","op":"is_empty"}]`)
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/items?filters="+f+"&sortBy=sku&sortDir=desc", nil, admin, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("filtered items: %d %s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if !strings.Contains(body, "R3-TEH-02") || strings.Contains(body, "R3-KOPI-01") {
			t.Fatalf("expected only R3-TEH-02 (brand empty), got %s", body)
		}

		// Invalid sort column -> 400
		badSort := doCoreReq(t, env.router, http.MethodGet, "/api/items?sortBy=nonexistent", nil, admin, nil)
		if badSort.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid sortBy, got %d %s", badSort.Code, badSort.Body.String())
		}

		// Invalid filter field -> 400
		badFilter := doCoreReq(t, env.router, http.MethodGet, "/api/parties?filters="+url.QueryEscape(`[{"field":"secret","op":"eq","value":"x"}]`), nil, admin, nil)
		if badFilter.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid filter field, got %d %s", badFilter.Code, badFilter.Body.String())
		}

		// Also verify accounts, warehouses, sales-orders, purchase-orders accept valid sortBy/filters
		for _, path := range []string{
			"/api/accounts?sortBy=code&sortDir=desc",
			"/api/warehouses?sortBy=name&sortDir=asc",
			"/api/sales-orders?sortBy=docDate&sortDir=desc",
			"/api/delivery-notes?sortBy=docDate&sortDir=desc",
			"/api/sales-invoices?sortBy=dueDate&sortDir=asc",
			"/api/purchase-orders?sortBy=docDate&sortDir=desc",
			"/api/goods-receipts?sortBy=docDate&sortDir=desc",
			"/api/vendor-bills?sortBy=dueDate&sortDir=asc",
		} {
			r := doCoreReq(t, env.router, http.MethodGet, path, nil, admin, nil)
			if r.Code != http.StatusOK {
				t.Fatalf("GET %s failed: %d %s", path, r.Code, r.Body.String())
			}
		}
	})
}
