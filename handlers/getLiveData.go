package handlers

import (
	"fmt"
	"net/http"
)

func getLiveData(liveid string, r *http.Request) string {

	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s/streams/%s.m3u8", scheme, r.Host, liveid)
}

func getWSUrl(r *http.Request) string {

	wsScheme := "ws"
	if r.TLS != nil {
		wsScheme = "wss"
	}
	return fmt.Sprintf("%s://%s/ws/live", wsScheme, r.Host)
}
