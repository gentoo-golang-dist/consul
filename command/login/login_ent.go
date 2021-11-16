//go:build consulent
// +build consulent

package login

import (
	"errors"
	"fmt"
	"io/ioutil"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"runtime"
	"strings"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/login/internal/base62"
)

type enterpriseCmd struct {
	listenAddr string // host:port

	sigintCh chan os.Signal

	testOpenChan chan string
}

const (
	defaultListenAddress = "localhost:8550"
)

func (c *cmd) initEnterpriseFlags() {
	c.flags.StringVar(&c.listenAddr, "oidc-callback-listen-addr", defaultListenAddress,
		"The address to bind a webserver on to handle the browser callback from the OIDC workflow.")
}

func (c *cmd) login() int {
	switch c.authMethodType {
	case "oidc":
		return c.oidcLogin()
	default:
		return c.bearerTokenLogin()
	}
}

func (c *cmd) oidcLogin() int {
	if c.bearerTokenFile != "" {
		c.UI.Error(fmt.Sprintf("'-bearer-token-file' flag should not be set for the oidc type"))
		return 1
	}
	c.bearerToken = ""

	if c.listenAddr == "" {
		c.listenAddr = defaultListenAddress
	}

	// Ensure that we don't try to use a token when performing a login
	// operation.
	c.http.SetToken("")
	c.http.SetTokenFile("")

	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error connecting to Consul agent: %s", err))
		return 1
	}

	// handle ctrl-c while waiting for the callback
	if c.sigintCh == nil {
		// If we already have configured the channel we assume that it's for a
		// test and we don't rig up actual signal handlers.
		c.sigintCh = make(chan os.Signal, 1)
		signal.Notify(c.sigintCh, os.Interrupt)
		defer signal.Stop(c.sigintCh)
	}

	doneCh := make(chan oidcLoginResp)

	authURL, clientNonce, err := c.fetchAuthURL(client)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error logging in: %s", err))
		return 1
	}

	mux := http.NewServeMux()

	// Set up callback handler
	mux.HandleFunc("/oidc/callback", c.callbackHandler(client, clientNonce, doneCh))

	listener, err := net.Listen("tcp", c.listenAddr)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error logging in: %s", err))
		return 1
	}
	defer listener.Close()

	// Open the default browser to the callback URL.
	fmt.Fprintf(os.Stderr, "Complete the login via your OIDC provider. Launching browser to:\n\n    %s\n\n\n", authURL)
	if c.testOpenChan == nil {
		if err := openURL(authURL); err != nil {
			fmt.Fprintf(os.Stderr, "Error attempting to automatically open browser: '%s'.\nPlease visit the authorization URL manually.", err)
		}
	} else {
		c.testOpenChan <- authURL
	}

	// Start local server
	go func() {
		err := http.Serve(listener, mux)
		if err != nil && err != http.ErrServerClosed {
			doneCh <- oidcLoginResp{nil, err}
		}
	}()

	// Wait for either the callback to finish or SIGINT to be received
	var (
		token *api.ACLToken
	)
	select {
	case s := <-doneCh:
		token, err = s.token, s.err
	case <-c.sigintCh:
		err = errors.New("Interrupted")
	}

	if err != nil {
		c.UI.Error(fmt.Sprintf("Error logging in: %s", err))
		return 1
	}

	if err := c.writeToSink(token); err != nil {
		c.UI.Error(fmt.Sprintf("Error writing token to file sink: %s", err))
		return 1
	}

	return 0
}

func (c *cmd) callbackHandler(
	client *api.Client,
	clientNonce string,
	doneCh chan<- oidcLoginResp,
) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		var response string

		query := req.URL.Query()
		code := query.Get("code")
		state := query.Get("state")

		// TODO(sso): do we have to implement form_post mode? PR 98 on the plugin repo
		token, _, err := client.ACL().OIDCCallback(&api.ACLOIDCCallbackParams{
			AuthMethod:  c.authMethodName,
			State:       state,
			Code:        code,
			ClientNonce: clientNonce,
		}, nil)
		if err != nil {
			summary, detail := parseError(err)
			response = errorHTML(summary, detail)
		} else {
			response = successHTML
		}

		w.Write([]byte(response))
		doneCh <- oidcLoginResp{token, err}
	}
}

type oidcLoginResp struct {
	token *api.ACLToken
	err   error
}

func (c *cmd) fetchAuthURL(client *api.Client) (string, string, error) {
	clientNonce, err := base62.Random(20)
	if err != nil {
		return "", "", err
	}

	auth := &api.ACLOIDCAuthURLParams{
		AuthMethod:  c.authMethodName,
		RedirectURI: fmt.Sprintf("http://%s/oidc/callback", c.listenAddr),
		ClientNonce: clientNonce,
		Meta:        c.meta,
	}

	authURL, _, err := client.ACL().OIDCAuthURL(auth, nil)
	if err != nil {
		return "", "", err
	}

	return authURL, clientNonce, nil
}

var errorRegex = regexp.MustCompile(`Unexpected response code: 500 \((.*)\)`)

// parseError converts error from the API into summary and detailed portions.
// This is used to present a nicer UI by splitting up *known* prefix sentences
// from the rest of the text. e.g.
//
//    "Unexpected response code: 500 (Token verification failed: No id_token found in response.)"
//
// becomes:
//
//    "Token verification failed", "No id_token found in response."
func parseError(err error) (string, string) {
	headers := []string{
		"Provider login failed",     // oidcauth.ProviderLoginFailedError
		"Token verification failed", // oidcauth.TokenVerificationFailedError
	}
	summary := "Login error"
	detail := ""

	errorParts := errorRegex.FindStringSubmatch(err.Error())
	if len(errorParts) != 2 {
		return summary, detail // no explicit match
	}

	message := errorParts[1]

	for _, h := range headers {
		trimmed := strings.TrimPrefix(message, h+": ")
		if trimmed != message {
			summary = h + "."
			detail = trimmed
			break
		}
	}
	if detail == "" {
		detail = message
	}

	return summary, detail
}

// openURL opens the specified URL in the default browser of the user.
// Source: https://stackoverflow.com/a/39324149/453290
func openURL(url string) error {
	var cmd string
	var args []string

	switch {
	case "windows" == runtime.GOOS || isWSL():
		cmd = "cmd.exe"
		args = []string{"/c", "start"}
		url = strings.Replace(url, "&", "^&", -1)
	case "darwin" == runtime.GOOS:
		cmd = "open"
	default: // "linux", "freebsd", "openbsd", "netbsd"
		cmd = "xdg-open"
	}
	args = append(args, url)
	return exec.Command(cmd, args...).Start()
}

// isWSL tests if the binary is being run in Windows Subsystem for Linux
func isWSL() bool {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return false
	}
	data, err := ioutil.ReadFile("/proc/version")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Unable to read /proc/version.\n")
		return false
	}
	return strings.Contains(strings.ToLower(string(data)), "microsoft")
}
