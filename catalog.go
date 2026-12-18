package main

// ResourceType describes one Intune object type that tuneformer can export: where Graph lists it and which
// microsoft365wp Terraform resource type imports it (by its Graph id).
type ResourceType struct {
	TfType    string // microsoft365wp resource type without the provider prefix
	ListPath  string // Graph beta collection path
	NameField string // Graph property used for the Terraform label
	// Keep, when set, decides per listed object whether it belongs to this type (e.g. odata type splits, built-ins).
	Keep func(obj map[string]any) bool
	// Skip, when set, returns why a listed object is left out on purpose (e.g. a subtype the provider cannot manage),
	// or "" to export it.
	Skip func(obj map[string]any) string
	// Parent, when set, lists this type under every object of another collection; the import id is then
	// "<parent id>/<id>".
	Parent *ChildOf
	// Singleton marks settings that always exist once: ListPath is the object itself, imported as "singleton".
	Singleton bool
	// ImportPrefix goes before the Graph id in the import id.
	ImportPrefix string
	// ForkOnly marks types that only exist in an extended build (fork) of the provider, not in terraprovider/microsoft365wp.
	ForkOnly bool
	Group    string // section in -list-resources and the summary
}

// ChildOf is the parent collection of a nested type: Path/<parent id>/Sub lists it. Child names are the parent's
// name followed by the child's NameField (or "assignment" when that is empty).
type ChildOf struct {
	Path, Sub, NameField string
}

const customConfigType = "#microsoft.graph.windows10CustomConfiguration"

func notBuiltIn(obj map[string]any) bool {
	b, _ := obj["isBuiltIn"].(bool)
	return !b
}

func odataTypeIs(t string) func(map[string]any) bool {
	return func(obj map[string]any) bool { return obj["@odata.type"] == t }
}

func odataTypeIsNot(t string) func(map[string]any) bool {
	return func(obj map[string]any) bool { return obj["@odata.type"] != t }
}

// Catalog lists every exported type, in the order the export runs. Base paths and type splits mirror the
// provider's own resources (workplace/services/*.go).
//
// Not in the catalog, because MS Graph refuses them to an app signing in with a client secret:
// mobility_management_policy (MDM/MAM user scope: "Unsupported app-only call") and windows_management_app
// (HTTP 500 for app-only reads).
var Catalog = []ResourceType{
	// Devices: configuration
	{TfType: "device_configuration", ListPath: "/deviceManagement/deviceConfigurations", NameField: "displayName", Keep: odataTypeIsNot(customConfigType), Group: "Configuration"},
	{TfType: "device_configuration_custom", ListPath: "/deviceManagement/deviceConfigurations", NameField: "displayName", Keep: odataTypeIs(customConfigType), Group: "Configuration"},
	{TfType: "device_management_configuration_policy", ListPath: "/deviceManagement/configurationPolicies", NameField: "name", Group: "Configuration"},
	{TfType: "device_management_intent", ListPath: "/deviceManagement/intents", NameField: "displayName", Group: "Configuration"},
	{TfType: "group_policy_configuration", ListPath: "/deviceManagement/groupPolicyConfigurations", NameField: "displayName", ForkOnly: true, Group: "Configuration"},
	{TfType: "browser_site_list", ListPath: "/admin/edge/internetExplorerMode/siteLists", NameField: "displayName", Group: "Configuration"},

	// Devices: compliance
	{TfType: "device_compliance_policy", ListPath: "/deviceManagement/deviceCompliancePolicies", NameField: "displayName", Group: "Compliance"},
	{TfType: "device_compliance_script", ListPath: "/deviceManagement/deviceComplianceScripts", NameField: "displayName", Group: "Compliance"},
	{TfType: "notification_message_template", ListPath: "/deviceManagement/notificationMessageTemplates", NameField: "displayName", Group: "Compliance"},

	// Devices: scripts and remediations
	{TfType: "device_management_script", ListPath: "/deviceManagement/deviceManagementScripts", NameField: "displayName", Group: "Scripts"},
	{TfType: "device_shell_script", ListPath: "/deviceManagement/deviceShellScripts", NameField: "displayName", Group: "Scripts"},
	{TfType: "device_custom_attribute_shell_script", ListPath: "/deviceManagement/deviceCustomAttributeShellScripts", NameField: "displayName", Group: "Scripts"},
	{TfType: "device_health_script", ListPath: "/deviceManagement/deviceHealthScripts", NameField: "displayName", Keep: deviceHealthScriptIsCustom, ForkOnly: true, Group: "Scripts"},

	// Windows updates
	{TfType: "windows_feature_update_profile", ListPath: "/deviceManagement/windowsFeatureUpdateProfiles", NameField: "displayName", Group: "Windows updates"},
	{TfType: "windows_driver_update_profile", ListPath: "/deviceManagement/windowsDriverUpdateProfiles", NameField: "displayName", Group: "Windows updates"},
	{TfType: "windows_quality_update_profile", ListPath: "/deviceManagement/windowsQualityUpdateProfiles", NameField: "displayName", ForkOnly: true, Group: "Windows updates"},
	{TfType: "windows_quality_update_policy", ListPath: "/deviceManagement/windowsQualityUpdatePolicies", NameField: "displayName", ForkOnly: true, Group: "Windows updates"},

	// Enrollment
	{TfType: "device_enrollment_configuration", ListPath: "/deviceManagement/deviceEnrollmentConfigurations", NameField: "displayName", Skip: unsupportedEnrollmentConfiguration, Group: "Enrollment"},
	{TfType: "azure_ad_windows_autopilot_deployment_profile", ListPath: "/deviceManagement/windowsAutopilotDeploymentProfiles", NameField: "displayName", Group: "Enrollment"},
	{TfType: "azure_ad_windows_autopilot_deployment_profile_assignment", Parent: &ChildOf{Path: "/deviceManagement/windowsAutopilotDeploymentProfiles", Sub: "assignments", NameField: "displayName"}, Group: "Enrollment"},
	{TfType: "apple_user_initiated_enrollment_profile", ListPath: "/deviceManagement/appleUserInitiatedEnrollmentProfiles", NameField: "displayName", ForkOnly: true, Group: "Enrollment"},
	{TfType: "apple_user_initiated_enrollment_profile_assignment", Parent: &ChildOf{Path: "/deviceManagement/appleUserInitiatedEnrollmentProfiles", Sub: "assignments", NameField: "displayName"}, ForkOnly: true, Group: "Enrollment"},
	{TfType: "dep_enrollment_profile", Parent: &ChildOf{Path: "/deviceManagement/depOnboardingSettings", Sub: "enrollmentProfiles", NameField: "tokenName"}, NameField: "displayName", Group: "Enrollment"},
	{TfType: "dep_default_enrollment_profile", Parent: &ChildOf{Path: "/deviceManagement/depOnboardingSettings", Sub: "enrollmentProfiles", NameField: "tokenName"}, NameField: "displayName", Keep: isDefault, Group: "Enrollment"},
	{TfType: "terms_and_conditions", ListPath: "/deviceManagement/termsAndConditions", NameField: "displayName", ForkOnly: true, Group: "Enrollment"},
	{TfType: "terms_and_conditions_assignment", Parent: &ChildOf{Path: "/deviceManagement/termsAndConditions", Sub: "assignments", NameField: "displayName"}, ForkOnly: true, Group: "Enrollment"},
	{TfType: "device_category", ListPath: "/deviceManagement/deviceCategories", NameField: "displayName", ForkOnly: true, Group: "Enrollment"},
	{TfType: "intune_branding_profile", ListPath: "/deviceManagement/intuneBrandingProfiles", NameField: "profileName", Group: "Enrollment"},

	// Apps
	{TfType: "mobile_app", ListPath: "/deviceAppManagement/mobileApps", NameField: "displayName", Group: "Apps"},
	{TfType: "mobile_app_relationships", ListPath: "/deviceAppManagement/mobileApps", NameField: "displayName", Keep: hasRelationships, ForkOnly: true, Group: "Apps"},
	{TfType: "mobile_app_category", ListPath: "/deviceAppManagement/mobileAppCategories", NameField: "displayName", Group: "Apps"},
	{TfType: "managed_device_mobile_app_configuration", ListPath: "/deviceAppManagement/mobileAppConfigurations", NameField: "displayName", Group: "Apps"},
	{TfType: "targeted_managed_app_configuration", ListPath: "/deviceAppManagement/targetedManagedAppConfigurations", NameField: "displayName", Group: "Apps"},
	{TfType: "android_managed_app_protection", ListPath: "/deviceAppManagement/androidManagedAppProtections", NameField: "displayName", Group: "Apps"},
	{TfType: "ios_managed_app_protection", ListPath: "/deviceAppManagement/iosManagedAppProtections", NameField: "displayName", Group: "Apps"},
	{TfType: "windows_managed_app_protection", ListPath: "/deviceAppManagement/windowsManagedAppProtections", NameField: "displayName", ForkOnly: true, Group: "Apps"},

	// Tenant administration
	{TfType: "device_and_app_management_assignment_filter", ListPath: "/deviceManagement/assignmentFilters", NameField: "displayName", Group: "Tenant administration"},
	{TfType: "role_scope_tag", ListPath: "/deviceManagement/roleScopeTags", NameField: "displayName", Keep: notBuiltIn, Group: "Tenant administration"},
	{TfType: "device_and_app_management_role_definition", ListPath: "/deviceManagement/roleDefinitions", NameField: "displayName", Keep: notBuiltIn, Group: "Tenant administration"},
	{TfType: "device_and_app_management_role_assignment", ListPath: "/deviceManagement/roleAssignments", NameField: "displayName", Group: "Tenant administration"},
	{TfType: "managed_device_cleanup_rule", ListPath: "/deviceManagement/managedDeviceCleanupRules", NameField: "displayName", ForkOnly: true, Group: "Tenant administration"},
	{TfType: "operation_approval_policy", ListPath: "/deviceManagement/operationApprovalPolicies", NameField: "displayName", ForkOnly: true, Group: "Tenant administration"},
	{TfType: "derived_credential", ListPath: "/deviceManagement/derivedCredentials", NameField: "displayName", ForkOnly: true, Group: "Tenant administration"},
	{TfType: "group_policy_uploaded_definition_file", ListPath: "/deviceManagement/groupPolicyUploadedDefinitionFiles", NameField: "fileName", ForkOnly: true, Group: "Tenant administration"},
	{TfType: "mobile_threat_defense_connector_microsoft_defender", ListPath: "/deviceManagement/mobileThreatDefenseConnectors/fc780465-2017-40d4-a0c5-307022471b92", Singleton: true, Group: "Tenant administration"},
}

// unsupportedEnrollmentConfiguration leaves out enrollment configuration subtypes the provider has no schema for
// (Windows Restore, a default Intune added in 2026), which terraform cannot import.
func unsupportedEnrollmentConfiguration(obj map[string]any) string {
	if obj["@odata.type"] == "#microsoft.graph.windowsRestoreDeviceEnrollmentConfiguration" {
		return "Windows Restore configuration: the provider has no schema for this subtype"
	}
	return ""
}

// isDefault keeps the ADE enrollment profiles marked as the default for their token.
func isDefault(obj map[string]any) bool {
	d, _ := obj["isDefault"].(bool)
	return d
}

// hasRelationships keeps the apps that depend on or supersede other apps (their relationships are exported).
func hasRelationships(obj map[string]any) bool {
	for _, k := range []string{"dependentAppCount", "supersedingAppCount"} {
		if n, _ := obj[k].(float64); n > 0 {
			return true
		}
	}
	return false
}

// deviceHealthScriptIsCustom leaves out the Microsoft-published (global) remediations, which cannot be managed.
func deviceHealthScriptIsCustom(obj map[string]any) bool {
	global, _ := obj["isGlobalScript"].(bool)
	return !global
}

// SelectTypes returns the catalog entries usable with the provider source, filtered by name if only is non-empty.
func SelectTypes(forkProvider bool, only map[string]bool) []ResourceType {
	var out []ResourceType
	for _, rt := range Catalog {
		if rt.ForkOnly && !forkProvider {
			continue
		}
		if len(only) > 0 && !only[rt.TfType] {
			continue
		}
		out = append(out, rt)
	}
	return out
}
