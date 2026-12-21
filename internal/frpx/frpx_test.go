package frpx

import (
	"strings"
	"testing"
)

func TestGuessKind(t *testing.T) {
	cases := []struct {
		name string
		cfg  string
		want string
	}{
		{
			name: "frpc dotted keys",
			cfg:  "serverAddr = \"1.2.3.4\"\nserverPort = 7000\n\n[[proxies]]\nname = \"ssh\"\n",
			want: "client",
		},
		{
			name: "frpc proxies only",
			cfg:  "[[proxies]]\nname = \"ssh\"\n",
			want: "client",
		},
		{
			name: "frps bindPort then webServer table",
			cfg:  "bindPort = 7000\n\n[webServer]\naddr = \"127.0.0.1\"\nport = 7500\n",
			want: "server",
		},
		{
			name: "comments do not count",
			cfg:  "# bindPort = 7000\nserverAddr = \"x\"\n",
			want: "client",
		},
		{
			name: "keys inside a table are not top level",
			cfg:  "[webServer]\nport = 7500\n",
			want: "",
		},
		{
			name: " undecided extras",
			cfg:  "transport.heartbeatInterval = 30\n",
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := GuessKind([]byte(c.cfg)); got != c.want {
				t.Fatalf("GuessKind = %q, want %q", got, c.want)
			}
		})
	}
}

func TestWithWebServerIsReadableBack(t *testing.T) {
	cfg := WithWebServer([]byte("serverAddr = \"1.2.3.4\"\n"), "client", 7401, "admin", "s3cret")
	text := string(cfg)
	if !strings.Contains(text, "store.path = \"./frpc.store.json\"") {
		t.Fatalf("frpc import needs store.path for the dashboard editor:\n%s", text)
	}
	port, user, pass := WebAuth(cfg)
	if port != 7401 || user != "admin" || pass != "s3cret" {
		t.Fatalf("WebAuth = %d/%q/%q", port, user, pass)
	}
	if got := WebBind(cfg); got != "127.0.0.1" {
		t.Fatalf("WebBind = %q", got)
	}

	// frps has no store file, and an explicit user must survive.
	server := string(WithWebServer([]byte("bindPort = 7000\n"), "server", 7501, "ops", "pw"))
	if strings.Contains(server, "store.path") {
		t.Fatalf("frps config must not get store.path:\n%s", server)
	}
	if _, user, _ := WebAuth([]byte(server)); user != "ops" {
		t.Fatalf("user = %q", user)
	}
}

func TestWebBindDetectsPublicDashboard(t *testing.T) {
	if got := WebBind([]byte("webServer.addr = \"0.0.0.0\"\nwebServer.port = 7500\n")); got != "0.0.0.0" {
		t.Fatalf("WebBind = %q, want 0.0.0.0", got)
	}
	if got := WebBind([]byte("bindPort = 7000\n")); got != "" {
		t.Fatalf("WebBind = %q, want empty when unset", got)
	}
}
