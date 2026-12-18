package onboard

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckWhatsApp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" || r.URL.Path != "/123" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid OAuth access token"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"display_phone_number":"+44 7700 900123","verified_name":"FarmExc","quality_rating":"GREEN","id":"123"}`))
	}))
	defer srv.Close()
	c := Config{WAToken: "good", WAPhoneID: "123", WAAppSecret: "s", WAVerifyToken: "v", WANumber: "+447700900123"}
	var out bytes.Buffer
	if !CheckWhatsApp(context.Background(), c, nil, srv.URL, &out) || !strings.Contains(out.String(), `name "FarmExc"`) {
		t.Fatal(out.String())
	}
	out.Reset()
	c.WANumber = "+447700900999"
	if CheckWhatsApp(context.Background(), c, nil, srv.URL, &out) || !strings.Contains(out.String(), "belongs to +447700900123") {
		t.Fatal(out.String())
	}
	out.Reset()
	c.WAToken = "bad"
	if CheckWhatsApp(context.Background(), c, nil, srv.URL, &out) || !strings.Contains(out.String(), "Invalid OAuth") {
		t.Fatal(out.String())
	}
	if CheckWhatsApp(context.Background(), Config{}, nil, srv.URL, &out) {
		t.Fatal("unconfigured must fail")
	}
}
