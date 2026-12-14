package cmd

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/spf13/cobra"

	"p2pstream/internal/buildinfo"
	"p2pstream/internal/server"
)

func init() {
	var diagnose, process bool
	health := &cobra.Command{Use: "server-health", Hidden: true, Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		// Fixed container loopback only. No credentials or redirects.
		client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		if len(args) == 1 {
			// Test the local public HTTPS virtual host, including certificate trust.
			client.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", "127.0.0.1:443")
			}}
			res, err := client.Get("https://" + args[0] + "/")
			if err != nil {
				return err
			}
			defer res.Body.Close()
			if res.StatusCode < 200 || res.StatusCode >= 400 {
				return errors.New("public route failed")
			}
			fmt.Println("ready")
			return nil
		}
		res, err := probeManagement(&client, "https://127.0.0.1:8081")
		if err != nil {
			if diagnose {
				fmt.Println("unreachable")
				return nil
			}
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != 204 || res.Header.Get("X-Server-Version") != buildinfo.Version {
			if diagnose {
				if res.StatusCode == http.StatusServiceUnavailable && res.Header.Get("X-Server-Version") == buildinfo.Version {
					fmt.Println("unhealthy")
				} else {
					fmt.Println("unexpected")
				}
				return nil
			}
			return errors.New("server not ready")
		}
		status := "ready"
		if res.Header.Get("X-Update-Held") == "true" {
			status = "held"
		} else if res.Header.Get("X-Update-Conflict") == "true" {
			status = "busy"
		}
		if process {
			fmt.Println(status, res.Header.Get("X-Update-Process"))
		} else {
			fmt.Println(status)
		}
		return nil
	}}
	health.Flags().BoolVar(&process, "process", false, "Include the running server process ID in the local probe result")
	health.Flags().BoolVar(&diagnose, "diagnose", false, "Report the local probe result for candidate failure classification")
	rootCmd.AddCommand(health)
}

func probeManagement(client *http.Client, endpoint string) (*http.Response, error) {
	cfg, err := server.ManagementProbeTLSConfig(os.Getenv("CONFIG_DIR"), os.Getenv("MANAGEMENT_PUBLIC_URL"))
	if err != nil {
		return nil, err
	}
	client.Transport = &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true}
	return client.Get(endpoint + "/_server_update_ready")
}
