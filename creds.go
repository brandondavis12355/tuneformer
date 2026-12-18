package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// LoadCredentials reads ARM_TENANT_ID / ARM_CLIENT_ID / ARM_CLIENT_SECRET (the provider's own variables) and, on a
// terminal, prompts for anything missing; the secret prompt does not echo.
func LoadCredentials(interactive bool) (Credentials, error) {
	c := Credentials{
		TenantID:     os.Getenv("ARM_TENANT_ID"),
		ClientID:     os.Getenv("ARM_CLIENT_ID"),
		ClientSecret: os.Getenv("ARM_CLIENT_SECRET"),
	}
	asking := interactive && (c.TenantID == "" || c.ClientID == "" || c.ClientSecret == "")
	if asking {
		fmt.Println("\n  Sign in with the Graph app registration (tuneformer -setup shows how to create one):")
	}
	if c.TenantID == "" && interactive {
		c.TenantID = prompt("Tenant ID (Directory ID): ")
	}
	if c.ClientID == "" && interactive {
		c.ClientID = prompt("Client ID (Application ID): ")
	}
	if c.ClientSecret == "" && interactive {
		c.ClientSecret = promptHidden("Client secret (not shown as you type): ")
	}
	if asking {
		fmt.Println()
	}
	if c.TenantID == "" || c.ClientID == "" || c.ClientSecret == "" {
		return c, errors.New("Set ARM_TENANT_ID, ARM_CLIENT_ID and ARM_CLIENT_SECRET (or run in a terminal to be prompted)")
	}
	return c, nil
}

// Env returns the terraform child environment: the caller's environment plus the credentials. TF_CLI_CONFIG_FILE
// (for a dev override build of the provider) passes through unchanged.
func (c Credentials) Env() []string {
	env := []string{}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "ARM_TENANT_ID=") || strings.HasPrefix(kv, "ARM_CLIENT_ID=") || strings.HasPrefix(kv, "ARM_CLIENT_SECRET=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "ARM_TENANT_ID="+c.TenantID, "ARM_CLIENT_ID="+c.ClientID, "ARM_CLIENT_SECRET="+c.ClientSecret)
}

func prompt(label string) string {
	fmt.Print("  " + label)
	return trimmedAnswer()
}

func promptHidden(label string) string {
	fmt.Print("  " + label)
	off := exec.Command("stty", "-echo")
	off.Stdin = os.Stdin
	_ = off.Run()
	s := trimmedAnswer()
	on := exec.Command("stty", "echo")
	on.Stdin = os.Stdin
	_ = on.Run()
	fmt.Println()
	return s
}
