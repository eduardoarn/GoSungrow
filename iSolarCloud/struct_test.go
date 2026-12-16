package iSolarCloud

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MickMake/GoSungrow/iSolarCloud/AppService/login"
)

// A failed login must report why, without going on to other requests.
func TestLoginReportsFailure(t *testing.T) {
	for name, test := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"blocked":  {405, "<html></html>", "405 Method Not Allowed (/v1/userService/login)"},
		"rejected": {200, `{"req_serial_num":"1","result_code":"1","result_msg":"success","result_data":{"login_state":"-1"}}`, `login_state "-1"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			var paths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()

			sg := NewSunGro(server.URL, t.TempDir())
			if err := sg.Init(); err != nil {
				t.Fatal(err)
			}
			err := sg.Login(login.SunGrowAuth{AppKey: "key", UserAccount: "user", UserPassword: "password", Force: true})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want it to contain %q", err, test.want)
			}
			if len(paths) != 1 {
				t.Errorf("requests = %v, want only the login", paths)
			}
		})
	}
}
