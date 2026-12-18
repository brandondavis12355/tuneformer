package main

import (
	"fmt"
	"strings"
)

// The Graph app registration guide shown by -setup and the main menu. README.md has the same steps in its
// "Set up the Graph app registration" section; keep the two in step.

type setupStep struct{ title, text string }

var setupSteps = []setupStep{
	{"Register the app", "In the Microsoft Entra admin center (entra.microsoft.com) go to Entra ID > App registrations > New registration. Name it so its purpose is clear, such as \"tuneformer (read-only)\", choose \"Accounts in this organizational directory only\" and leave the redirect URI empty."},
	{"Note the IDs", "On the app's Overview page, the Application (client) ID is ARM_CLIENT_ID and the Directory (tenant) ID is ARM_TENANT_ID."},
	{"Add the permissions", "Go to API permissions > Add a permission > Microsoft Graph > Application permissions and add the permissions below. The default delegated User.Read isn't used and can be removed."},
	{"Grant admin consent", "Select \"Grant admin consent for <tenant>\". This needs an admin who can consent to Microsoft Graph application permissions (Global Administrator or Privileged Role Administrator). Every permission should then read Granted."},
	{"Create the secret", "Go to Certificates & secrets > Client secrets > New client secret and pick an expiry. The value is shown only once: keep it in a secret store (password manager or vault) and read it from there into ARM_CLIENT_SECRET. Never put it in a file in an export folder."},
	{"Check it", "Run tuneformer with a dry run. The sign-in step shows how many Graph permissions the token holds, and any type the app can't read is listed with a 403 forbidden hint."},
}

type setupPermission struct{ name, covers string }

var setupPermissions = []setupPermission{
	{"DeviceManagementConfiguration.Read.All", "configuration profiles (custom OMA-URI too), settings catalog, endpoint security, administrative templates and uploaded ADMX files, compliance policies and scripts, notification templates, Windows update profiles, assignment filters, derived credentials"},
	{"DeviceManagementScripts.Read.All", "platform scripts (PowerShell, macOS shell, custom attributes) and remediations"},
	{"DeviceManagementServiceConfig.Read.All", "enrollment configurations (ESP, limits, restrictions, Windows Hello), Autopilot profiles and assignments, Apple ADE and user-initiated enrollment profiles, terms and conditions, Company Portal branding, Defender mobile threat defense connector"},
	{"DeviceManagementApps.Read.All", "apps and their relationships, app categories, app configuration and app protection policies"},
	{"DeviceManagementRBAC.Read.All", "scope tags, Intune roles and role assignments, Multi Admin Approval policies"},
	{"DeviceManagementManagedDevices.Read.All", "device categories and device cleanup rules"},
	{"BrowserSiteLists.Read.All", "Edge Internet Explorer mode site lists (the Global Reader role is not enough)"},
}

// permissionRules map a Graph path to the permission in setupPermissions that reads it; the first match wins and
// the rest of /deviceManagement needs DeviceManagementConfiguration.Read.All.
var permissionRules = []struct{ contains, permission string }{
	{"/admin/edge/", "BrowserSiteLists.Read.All"},
	{"/deviceAppManagement/", "DeviceManagementApps.Read.All"},
	{"/roleScopeTags", "DeviceManagementRBAC.Read.All"},
	{"/roleDefinitions", "DeviceManagementRBAC.Read.All"},
	{"/roleAssignments", "DeviceManagementRBAC.Read.All"},
	{"/operationApprovalPolicies", "DeviceManagementRBAC.Read.All"},
	{"/deviceManagementScripts", "DeviceManagementScripts.Read.All"},
	{"/deviceShellScripts", "DeviceManagementScripts.Read.All"},
	{"/deviceCustomAttributeShellScripts", "DeviceManagementScripts.Read.All"},
	{"/deviceHealthScripts", "DeviceManagementScripts.Read.All"},
	{"/deviceCategories", "DeviceManagementManagedDevices.Read.All"},
	{"/managedDeviceCleanupRules", "DeviceManagementManagedDevices.Read.All"},
	{"/deviceEnrollmentConfigurations", "DeviceManagementServiceConfig.Read.All"},
	{"/windowsAutopilotDeploymentProfiles", "DeviceManagementServiceConfig.Read.All"},
	{"/appleUserInitiatedEnrollmentProfiles", "DeviceManagementServiceConfig.Read.All"},
	{"/depOnboardingSettings", "DeviceManagementServiceConfig.Read.All"},
	{"/termsAndConditions", "DeviceManagementServiceConfig.Read.All"},
	{"/intuneBrandingProfiles", "DeviceManagementServiceConfig.Read.All"},
	{"/mobileThreatDefenseConnectors", "DeviceManagementServiceConfig.Read.All"},
	{"/deviceManagement/", "DeviceManagementConfiguration.Read.All"},
}

// permissionFor names the Graph application permission a resource type is read with ("" when unknown).
func permissionFor(rt ResourceType) string {
	path := rt.ListPath
	if rt.Parent != nil {
		path = rt.Parent.Path
	}
	for _, r := range permissionRules {
		if strings.Contains(path, r.contains) {
			return r.permission
		}
	}
	return ""
}

var setupNotes = []string{
	"Read.All only: tuneformer never writes, so don't grant any ReadWrite permission for it. With -resources you only need the permissions for those types.",
	"Encrypted custom OMA-URI values would need DeviceManagementConfiguration.ReadWrite.All; tuneformer tells the provider to skip them, so the read permission is enough (-keep-secrets turns that off).",
	"An app holding only this Read.All set hasn't been run end to end yet; testing used the ReadWrite versions.",
	"When the secret expires, sign-in fails with invalid_client: create a new secret (step 5).",
}

// guideWidth is the text width of the guide, inside a terminal at least 90 columns wide.
const guideWidth = 84

// ShowSetup prints the Graph app registration guide.
func (u *UI) ShowSetup() {
	u.Section("Set up the Graph app registration")
	fmt.Println()
	for _, l := range wrap("tuneformer signs in as an Entra ID app with a client secret: application permissions, no user sign-in. One app per tenant is enough; give it read permissions only.", guideWidth) {
		fmt.Println("  " + l)
	}
	for i, s := range setupSteps {
		fmt.Printf("\n  %s %s\n", u.bold(u.fg(okGreen, fmt.Sprintf(" %d ", i+1))), u.bold(u.fg(skyBlue, s.title)))
		for _, l := range wrap(s.text, guideWidth-5) {
			fmt.Println("      " + l)
		}
	}
	u.Section("Microsoft Graph application permissions")
	fmt.Println()
	for _, p := range setupPermissions {
		fmt.Printf("  %s %s\n", u.fg(okGreen, "✔"), u.bold(u.fg(intuneBlue, p.name)))
		for _, l := range wrap(p.covers, guideWidth-4) {
			fmt.Println("    " + u.fg(dimGray, l))
		}
	}
	u.Section("Notes")
	fmt.Println()
	for _, n := range setupNotes {
		for i, l := range wrap(n, guideWidth-4) {
			mark := "  "
			if i == 0 {
				mark = u.fg(skyBlue, "▪ ")
			}
			fmt.Println("  " + mark + l)
		}
	}
	fmt.Println()
	fmt.Println("  " + u.fg(dimGray, "The same steps are in README.md, \"Set up the Graph app registration\"."))
}

// wrap breaks s into lines of at most width runes, at spaces.
func wrap(s string, width int) []string {
	var lines []string
	line := ""
	for _, w := range strings.Fields(s) {
		switch {
		case line == "":
			line = w
		case len([]rune(line))+1+len([]rune(w)) <= width:
			line += " " + w
		default:
			lines = append(lines, line)
			line = w
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}
