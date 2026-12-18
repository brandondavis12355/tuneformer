<p align="center">
  <img src="assets/banner.svg" alt="tuneformer: Intune to Terraform, read-only" width="100%">
</p>

<p align="center">
  <b>Take a read-only snapshot of a Microsoft Intune tenant and turn it into a Terraform project.</b>
</p>

<p align="center">
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-39FF14?style=flat-square&labelColor=0B1526"></a>
  <img alt="Go 1.27+" src="https://img.shields.io/badge/go-1.27%2B-0078D4?style=flat-square&logo=go&logoColor=white&labelColor=0B1526">
  <img alt="Terraform 1.5+" src="https://img.shields.io/badge/terraform-1.5%2B-50B4F5?style=flat-square&logo=terraform&logoColor=white&labelColor=0B1526">
  <img alt="Microsoft Graph: read-only" src="https://img.shields.io/badge/MS%20Graph-read--only-00458C?style=flat-square&labelColor=0B1526">
  <img alt="No Go dependencies" src="https://img.shields.io/badge/dependencies-stdlib%20only-8C96A5?style=flat-square&labelColor=0B1526">
</p>

<p align="center">
  <a href="#build">Build</a> ·
  <a href="#set-up-the-graph-app-registration">Set up</a> ·
  <a href="#use">Use</a> ·
  <a href="#what-you-get">What you get</a> ·
  <a href="#coverage">Coverage</a> ·
  <a href="#troubleshooting-logs">Logs</a>
</p>

tuneformer writes a project for the `microsoft365wp` provider: one file per resource type, import blocks for every
object, and references between objects (assignment filters, role definitions, app categories) wired up.

It works like [jamformer](https://github.com/Jamf-Concepts/jamformer) does for Jamf: it discovers objects, writes
`import {}` blocks, lets `terraform plan -generate-config-out` write the configuration, then cleans it up.

<p align="center">
  <img src="assets/menu.svg" alt="The tuneformer main menu in a terminal" width="760">
</p>

> Treat the output as a first draft for learning, review, migration planning or drift comparison. It isn't
> production-ready infrastructure as code until a person has reviewed names, secrets, assignments and references.

## Read-only by design

- **MS Graph:** the client can only send `GET` (anything else returns `ErrNotReadOnly`), and only to
  `https://graph.microsoft.com/beta`. The one `POST` goes to the Entra ID token endpoint to sign in.
- **Terraform:** only `init`, `plan`, `fmt` (on the export's own files), `validate`, `providers schema` and `show` (of tuneformer's own plan file) run; `apply` and `import` are refused in code. A plan with
  import blocks only reads objects; it writes no state (`-lock=false`, no state file is created).
- **Output folder:** must be new or empty, or an earlier tuneformer export (with `-force`). tuneformer refuses any
  folder holding Terraform state (local, workspace or an initialised backend) or `.tf` files it did not write, even
  with `-force`, so it can never overwrite or delete a real project's configuration.
- **Token:** the bearer token only goes to MS Graph: a `nextLink` pointing anywhere else is refused. Throttled (429)
  and failed (5xx) requests are retried with back-off, which Ctrl-C stops.
- **Credentials:** read from `ARM_TENANT_ID`, `ARM_CLIENT_ID` and `ARM_CLIENT_SECRET` (or prompted for, with the
  secret hidden), and passed to Terraform through its environment. They are never written to the output folder or
  printed.

The app registration only needs **read** permissions; see [Set up the Graph app registration](#set-up-the-graph-app-registration).
A type the app can't read is skipped and listed in the report; the rest of the export carries on.

## Build

```bash
make build        # or: go build -o tuneformer .
make test         # unit tests, incl. the read-only guards and output folder safety; no tenant needed
```

Needs Go 1.27+ to build and Terraform 1.5+ on `PATH` (or `-terraform-path`) to run. It has no Go dependencies
outside the standard library.

## Set up the Graph app registration

`./tuneformer -setup` (or **3** in the main menu) shows these steps in the terminal.

tuneformer signs in as an Entra ID app with a client secret (application permissions, no user sign-in). One app
per tenant is enough; give it read permissions only.

1. **Register the app.** In the [Microsoft Entra admin center](https://entra.microsoft.com), go to
   **Entra ID > App registrations > New registration**. Use a name that says what it is, such as
   `tuneformer (read-only)`. Choose **Accounts in this organizational directory only** and leave the redirect URI
   empty.
2. **Note the IDs.** On the app's **Overview** page, the **Application (client) ID** is `ARM_CLIENT_ID` and the
   **Directory (tenant) ID** is `ARM_TENANT_ID`.
3. **Add the permissions.** Go to **API permissions > Add a permission > Microsoft Graph > Application
   permissions** and add the permissions in the table below. The default delegated `User.Read` isn't used and can
   be removed.
4. **Grant admin consent.** Select **Grant admin consent for <tenant>**. This needs an admin who can consent to
   Microsoft Graph application permissions (Global Administrator or Privileged Role Administrator). Every
   permission's status should then read **Granted**.
5. **Create the secret.** Go to **Certificates & secrets > Client secrets > New client secret** and pick an
   expiry. The value is shown only once: keep it in a secret store (password manager or vault) and read it from there into `ARM_CLIENT_SECRET`
   (see [Use](#use)). Never put it in a file in this folder or in an export.
6. **Check it.** Run `./tuneformer -dry-run`. The sign-in step shows how many Graph permissions the token holds,
   and any type the app can't read is listed with a `403 forbidden` hint that names the permission to add.

| Application permission | What tuneformer reads with it |
| :-- | :-- |
| `DeviceManagementConfiguration.Read.All` | Configuration profiles (including custom OMA-URI), settings catalog, endpoint security intents, administrative templates and uploaded ADMX files, compliance policies and compliance scripts, notification templates, Windows feature, driver and quality update profiles, assignment filters, derived credentials (expected; not yet tested against a tenant that has them) |
| `DeviceManagementScripts.Read.All` | Platform scripts (Windows PowerShell, macOS shell, custom attributes) and remediations |
| `DeviceManagementServiceConfig.Read.All` | Enrollment configurations (ESP, limits, restrictions, Windows Hello), Autopilot deployment profiles and their assignments, Apple ADE (DEP) and user-initiated enrollment profiles, terms and conditions and their assignments, Company Portal branding, the Microsoft Defender mobile threat defense connector |
| `DeviceManagementApps.Read.All` | Apps and their relationships (dependencies, supersedence), app categories, app configuration policies, app protection policies |
| `DeviceManagementRBAC.Read.All` | Scope tags, Intune role definitions and role assignments, Multi Admin Approval policies |
| `DeviceManagementManagedDevices.Read.All` | Device categories and device cleanup rules |
| `BrowserSiteLists.Read.All` | Edge Internet Explorer mode site lists (the Global Reader role is not enough) |

Notes:

- **Read.All only.** tuneformer never writes, so don't grant any `ReadWrite` permission for it. If you only export
  some types (`-resources`), you only need the permissions for those.
- **Encrypted custom OMA-URI values** (string, string XML and base64 settings) can only be read back with
  `DeviceManagementConfiguration.ReadWrite.All`. tuneformer redacts them anyway, so it sets the provider's
  `TF_M365WP_SKIP_OMA_SETTING_SECRET_DECRYPTION=1` and the read permission is enough. The value comes out empty in
  the export and the provider prints a warning. `-keep-secrets` turns this off; then the app needs the ReadWrite
  permission to see those values.
- **Script permission.** Some of Microsoft's API pages for scripts only name `DeviceManagementConfiguration.Read.All`.
  Grant `DeviceManagementScripts.Read.All` as well: a test tenant refused script and remediation reads
  without it.
- **Fork-only types** (remediations, administrative templates, device categories, terms and conditions, cleanup
  rules, Apple enrollment profiles) use the same permissions as the table shows.
- **What was tested.** Testing used an app holding the `ReadWrite.All` versions of these
  permissions. The table comes from Microsoft's per-endpoint permission lists and the provider docs; an app with
  only the `Read.All` set above hasn't yet been run end to end.
- **Secret expiry.** When the secret expires, sign-in fails with `invalid_client`; create a new secret in step 5.

## Use

Started in a terminal without `-out`, `-yes`, `-dry-run` or `-resources`, tuneformer clears the screen, plays the
intro and shows the main menu:

| Key | |
| :-- | :-- |
| `1` | Export Intune to Terraform |
| `2` | Dry run: discover and write import blocks, without Terraform |
| `3` | Set up the Graph app registration: the steps and API permissions |
| `4` | Exportable resource types |
| `q` | Quit |

With any of those flags, or `-no-menu`, it starts the export straight away.

```bash
export ARM_TENANT_ID=... ARM_CLIENT_ID=...
read -rs ARM_CLIENT_SECRET && export ARM_CLIENT_SECRET   # or read it from your secret store

./tuneformer                                             # asks where to save, then exports with the upstream provider
./tuneformer -out intune-export                          # same, into a folder named up front
./tuneformer -list-resources                             # what can be exported
./tuneformer -resources device_compliance_policy,mobile_app -out compliance-and-apps
./tuneformer -dry-run -out discovery-only                # Graph discovery and import blocks only
```

### Extended provider builds

tuneformer uses the upstream provider unless it finds a locally built fork of the provider, which it then uses
through a Terraform dev override under the source address `local/microsoft365wp`. No such fork is published with tuneformer.
A fork can add Intune resource types upstream doesn't have (remediations, ADMX profiles, device categories, terms
and conditions, cleanup rules, Apple enrollment profiles: the "fork-only" types in `-list-resources`) and write
subtypes upstream can't (see "Subtypes the provider can't write" below). Fork-only types are exported only when a
fork is in use. The first line after sign-in names the provider in use and where it came from. tuneformer looks
for a build (a `terraform-provider-microsoft365wp` binary), in order:

1. at `TF_CLI_CONFIG_FILE`, if it already has a dev override for `local/microsoft365wp`;
2. in `$TUNEFORMER_PROVIDER_DIR`;
3. in a `bin/` folder in the output folder or any folder above it, so a repo that keeps its build at
   `bin/terraform-provider-microsoft365wp` uses it for any export inside the repo;
4. in the folder tuneformer runs from.

When it finds a build, it writes a one-off terraform CLI config for it in a temporary folder (not in the export)
and deletes it at the end. `-provider-source` turns the search off: `-provider-source terraprovider/microsoft365wp`
forces the upstream provider. If `TF_CLI_CONFIG_FILE` is set without a fork override, tuneformer leaves it alone
and uses the upstream provider.

### Choosing the output folder

Without `-out`, tuneformer asks for a folder before it signs in or writes anything. On a Mac it opens the
Finder folder dialog; over SSH, with `-no-gui`, or on other systems it asks in the terminal (`~` works, an empty
answer cancels). Then it confirms the choice:

- A new or empty folder is used as it is.
- A folder holding an earlier tuneformer export can be replaced; the question defaults to No.
- Any other folder gets a new `intune-export-YYYYMMDD-HHMMSS` subfolder, so nothing in it is touched.

When stdin or stdout isn't a terminal (scripts, CI), `-out` is required.

### Save or cancel

tuneformer builds the whole export in a private temporary folder first. At the end it lists the files and asks
whether to save them to the output folder (`[Y/n]`). Only then is the output folder created or changed; cancel,
Ctrl-C or an error leave it exactly as it was, and the temporary folder is deleted. The output folder is checked
again just before saving, in case something changed during the run. `-yes` saves without asking, and outside a
terminal tuneformer saves without asking. Terraform's `.terraform` working folder isn't saved: run
`terraform init` in the export before you plan.

Once the export starts (after the folder and sign-in questions), keys do nothing and aren't shown, so a stray Enter
can't skip a step or answer the save question. Every question also throws away anything typed before it appeared.
Ctrl-C still stops the run; nothing is saved and the terminal is put back as it was.

| Flag | Default | |
| :-- | :-- | :-- |
| `-out` | asks | Output folder, new or empty (`-force` replaces an earlier tuneformer export); without it, tuneformer asks |
| `-no-gui` | off | Ask for the output folder in the terminal instead of the macOS folder dialog |
| `-no-menu` | off | Start the export straight away instead of showing the main menu |
| `-setup` | off | Show how to set up the Graph app registration and its permissions, then exit |
| `-yes` | off | Save the export without the Save or cancel question at the end |
| `-provider-source` | the local fork if found, else `terraprovider/microsoft365wp` | Given, it turns off the fork search; any source but upstream enables the fork-only types |
| `-provider-version` | `>= 0.21.8` (upstream) | Version constraint, none for a fork or dev build |
| `-resources` | all | Comma-separated types, with or without the `microsoft365wp_` prefix |
| `-keep-secrets` | off | Keep values that look like secrets (they are redacted by default); encrypted custom OMA-URI values then need `DeviceManagementConfiguration.ReadWrite.All` |
| `-dry-run` | off | Discover and write import blocks without running Terraform |
| `-debug` | off | Keep Terraform's output in `.tuneformer-*.log` in the output folder |
| `-no-splash` | off | Skip the banner and startup animation |

The startup animation (about three seconds) draws a 3D managed laptop behind a neon scan line, turns it round once,
dissolves it, then reveals the TUNEFORMER banner, pops it out of the screen and shimmers it. It plays only on a
colour terminal at least 93 columns wide. Ctrl-C stops it, and `TUNEFORMER_NO_INTRO=1` skips it while keeping the banner.
In a terminal, tuneformer clears the screen when an export starts (the scrollback is kept). Colour is off when stdout isn't a terminal, `NO_COLOR` is set or `TERM=dumb`. The palette follows Intune: dark
blue, Intune blue and light blue, with neon green for success.

## What you get

```
intune-export/
├── provider.tf                        # provider, credentials from ARM_* environment variables
├── device_compliance_policy.tf        # one file per resource type…
├── device_compliance_policy_import.tf # …and its import blocks, with each object's display name
├── mobile_app.tf
├── mobile_app_import.tf
├── …
└── TUNEFORMER_REPORT.md               # inventory, placeholders, files that move together, next steps
```

Each type is a pair of files, so you can move Intune into Terraform one type at a time: copy `<type>.tf` and
`<type>_import.tf` into your Terraform project, run `terraform init` and `terraform plan`, and apply. Some types
refer to others (an app configuration policy to its app, a role assignment to its role); the report's "Files that
move together" lists them, so move those pairs too or replace the references with the ids from the import files.
Import blocks only matter for the first apply: once the objects are in state, delete the `_import.tf` files.

Post-processing:
- **Nulls:** attributes that are `null` are dropped.
- **Secrets:** values of attributes named like secrets (`*password`, `*_secret`, `pre_shared_key`, `passphrase`,
  `private_key`, `api_key`, `psk`) become `REDACTED-BY-TUNEFORMER`. Attributes the provider marks sensitive are left
  as Terraform writes them (`null # sensitive`).
- **References:** Graph IDs of other exported objects become references. Script and JSON heredocs are left
  untouched.
- **Unsupported subtypes:** objects the provider has no schema for (the Windows Restore default enrollment
  configuration, for example) are left out before Terraform runs and listed in the report.
- **Subtypes the provider can't write:** some Graph types come back from the provider with none of the subtype
  blocks its schema requires exactly one of, so their configuration could never validate. Seen in testing: Enterprise
  App Catalog apps (`win32CatalogApp`), VPP apps (`iosVppApp`, read-only in the provider), trusted root, PKCS and
  imported PFX certificate profiles, kiosk, domain join and macOS endpoint protection profiles. tuneformer finds
  them in the plan, leaves them out, plans again, and lists each with its Graph type in the report under "Objects
  the provider can't write as configuration". A provider fork (see "Extended provider builds") can add support for
  these, so with it they are exported like any other object; with the upstream provider, keep managing them in the
  Intune admin center.
- **Failing objects:** any other object the provider can't read is removed and planned again, and the report says
  why.
- **Compared with Intune:** tuneformer plans the finished export once more (read-only, like every plan here; the
  plan file goes to a temporary folder outside the export and is deleted). A faithful export plans as imports only.
  terraform's config generator writes an empty string as null, so where Intune holds `""` the first apply would
  write the provider default instead; tuneformer puts those `""` back. Anything else the first apply would still
  change is listed in the report under "Changes the first plan would show". In testing, a 105-object export
  planned as imports only.
- **Formatting:** `terraform fmt` lines up the files after the null lines are gone. The report lists each Terraform
  error once (a validator repeats the same error for every path it checks).

## Progress

Each step shows a spinner, and a progress bar where the amount of work is known. When one action runs for more than
5 seconds, a dim line below it says what it is working on and for how long: for example the Microsoft Graph
collection and page being read, or which Terraform command is running and why it can take a while.

## Troubleshooting logs

Every export run writes `logs/tuneformer-YYYYMMDD-HHMMSS.log` in the folder that holds the tuneformer binary (or,
if that folder can't be written, in your cache folder: `~/Library/Caches/tuneformer/logs` on a Mac). The summary box
and any error message show the path. The 20 newest logs are kept.

A log records the version and arguments, every step, every MS Graph request (method, path, HTTP status, size, time
and retries), each Terraform command (exit code, time and its errors), and your menu and folder answers. It never
records the client secret, the access token, query strings or Intune settings, and only you can read it (`0600`).
For Terraform's full output, add `-debug`: that keeps `.tuneformer-*.log` files in the output folder.

## Coverage

tuneformer exports every Intune resource type the provider has that MS Graph lets an app read (run
`./tuneformer -list-resources` for the list, fork-only types included). Tested against a sandbox tenant: 105
objects of 45 types, `terraform validate` without errors, and a plan of the export that imports all of them.

**Placeholders.** Some objects can't meet the provider's schema as exported, because Intune doesn't return a value
for a required argument: an app's package (`source_file`, `source_sha256`), an uploaded ADMX file's content, or
the company name and privacy URL of the default Company Portal branding. tuneformer reads the provider's schema
(`terraform providers schema -json`), fills each missing required argument with `TUNEFORMER-FILL-IN` (or 0,
`false`, `[]`), and adds it to the resource's `lifecycle { ignore_changes }`. That way validate passes and a plan
doesn't send the placeholder. The report lists every placeholder. Set real values before you remove them from
`ignore_changes`.

**Plans that still show changes.** A plan of a fresh export can show a few in-place updates that come from the
provider, not from Intune. Where Intune stores nothing (`null`) for a description or contact field, the provider
defaults it to `""`, and the ESP's default error message reads back differently from how it's written. Applying
them only writes those empty or default values.

**Not exported:**

- **Refused to app-only sign-in:** MDM/MAM user scope (`mobility_management_policy`: "Unsupported app-only call")
  and the Windows management app settings (`windows_management_app`: HTTP 500).
- **No provider resource:** for example reusable policy settings, Microsoft Tunnel, Apple push certificate, VPP and
  ADE tokens, managed Google Play, Cloud PKI and certificate connectors. Configure or document these by hand.
- **App packages:** the `.intunewin` and other installer files. Intune keeps them encrypted and never returns the
  key, so they can't be rebuilt from MS Graph.
- **Alternate forms:** `device_management_configuration_policy_json` (the same settings catalog policies as
  `device_management_configuration_policy`).
- **Entra ID, Windows 365 and app proxy** resources of the provider, which aren't Intune.

## Third parties

- **Services:** MS Graph (`graph.microsoft.com`) and Entra ID sign-in (`login.microsoftonline.com`).
- **Terraform** (HashiCorp).
- **Provider:** `terraprovider/microsoft365wp`, or a fork of it. It's licensed under BSL 1.1: check its licence terms
  before production use.

## License

tuneformer is licensed under the [MIT License](LICENSE). The `microsoft365wp` provider it runs is a separate project
under its own licence (BSL 1.1; see "Third parties").

---

_Built with AI assistance (Claude); review before circulating._
