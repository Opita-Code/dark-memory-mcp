# Windows Authenticode Code Signing

Windows 11 **Smart App Control** enforces a deny-by-default policy for unsigned binaries without public cloud reputation. Running an unsigned `dark-mem-mcp.exe` triggers Code Integrity events `3118` / `3077` (*"An Application Control policy has blocked this file"*).

`.github/workflows/build-mcpb.yml` includes an opt-in `sign-windows` job that signs `dark-mem-mcp-amd64.exe` and `dark-mem-mcp-arm64.exe` with SHA-256 Authenticode + RFC 3161 timestamping **before** `.mcpb` packaging and GitHub Release upload, and verifies `Get-AuthenticodeSignature` returns `Valid`.

When `WINDOWS_SIGNING_PROVIDER` is unset, `sign-windows` is skipped cleanly so forks and local tests are unaffected.

## Option A: SignPath Foundation (free for open source)

1. Apply for an open-source certificate at [SignPath Foundation](https://signpath.org/).
2. Configure the following GitHub Repository **Variables**:
   - `WINDOWS_SIGNING_PROVIDER` = `signpath`
   - `SIGNPATH_ORG_ID`
   - `SIGNPATH_PROJECT_SLUG`
   - `SIGNPATH_SIGNING_POLICY_SLUG`
   - `SIGNPATH_ARTIFACT_CONFIG_SLUG`
3. Configure the GitHub Repository **Secret**:
   - `SIGNPATH_API_TOKEN`

## Option B: Microsoft Artifact Signing (Azure)

1. Provision an **Artifact Signing** account and certificate profile in Azure with federated OIDC credentials for this GitHub repository.
2. Configure the following GitHub Repository **Variables**:
   - `WINDOWS_SIGNING_PROVIDER` = `azure`
   - `AZURE_SIGNING_ENDPOINT` (e.g. `https://eus.codesigning.azure.net/`)
   - `AZURE_SIGNING_ACCOUNT`
   - `AZURE_SIGNING_CERT_PROFILE`
3. Configure the GitHub Repository **Secrets**:
   - `AZURE_CLIENT_ID`
   - `AZURE_TENANT_ID`
   - `AZURE_SUBSCRIPTION_ID`
