package app

import (
	"net/http"
	"net/http/cookiejar"
	"strconv"
)

func itoa(i int) string { return strconv.Itoa(i) }

func newJar() http.CookieJar {
	j, _ := cookiejar.New(nil)
	return j
}
