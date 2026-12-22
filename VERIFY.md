# Checking this release

Open the [public setup page](https://lewiswjackson.com/investing/satellite). Click **Read the prompt** to see the setup message and its pinned GitHub revision. The source build needs [Git](https://git-scm.com/downloads), [Go 1.24 or newer](https://go.dev/dl/) and Apple Command Line Tools on macOS. No account is required for the public source.

## Before building

1. Match `git rev-parse HEAD` to the full commit in the setup message. Use a clean detached checkout. Never substitute main for a pinned commit.
2. From the checkout root, run `shasum -a 256 -c SHA256SUMS` on Mac or `sha256sum -c SHA256SUMS` on Linux. For Windows PowerShell, use the check below.
3. Inspect the actual code in dashboard/cmd/install before allowing it to run. The hashes compare files with this checkout. They provide no publisher signature or notarization.
4. Check the bundled Coinbase CLI license in dashboard/thirdparty. The optional broker adapter expects Node.js 22 or later. Public radar data comes from research-api.pelyr.com. Review the CLI and its Coinbase destinations separately before any financial use.

```powershell
Get-Content -LiteralPath SHA256SUMS | ForEach-Object {
  if ($_ -notmatch '^([a-f0-9]{64})  (.+)$') { throw 'Malformed manifest' }
  $expected = $Matches[1]
  $path = $Matches[2]
  $actual = (Get-FileHash -LiteralPath $path -Algorithm SHA256 -ErrorAction Stop).Hash
  if ($actual -ne $expected) { throw "Mismatch for $path" }
}
```

## Local checks without an account

Run the commands from the dashboard directory with the local toolchain. These checks use temporary test directories and broker doubles. Any private comparison data is deliberately absent.

```text
go test -count=1 ./...
go vet ./...
```

The installation command in [the guide](INSTALL.md) creates a new folder named JacksonSatellite directly under the owner's home directory. It refuses an existing app folder or a JacksonSatellite profile in the OS configuration directory. It adds no startup entry and does not launch the broker. Inspect the output executable with `--version` and `--strategy`.

For an isolated inspection, use `--offline --data-dir` followed by the absolute path of a fresh, empty temporary directory. Never use a real profile for this. This mode has no account or feed access. The ordinary service uses 127.0.0.1 on port 47261 and writes its local profile under JacksonSatellite in the OS configuration directory. Keep the session file and browser fragment private. The `--status` command reads a snapshot. Check that its timestamp advances before treating the process as running.

## Website checks

The installer can use `--setup-status` to identify the next action without reading account details. The new `--open-setup` command is only for a disconnected, running service at the key setup step. It requests Chrome for the verified local dashboard and the fixed Coinbase key settings URL. It never creates a key or presses an account control. In the tests both launches use local doubles.

Check that **Install Strategy** requests Google Chrome for Coinbase while the setup page remains open. If the browser declines the app link, the viewer must still be able to get the official Coinbase address. A request to open Chrome does not prove the app accepted it.

On desktop, check that one gesture requests https://www.coinbase.com/home and a **new Claude Code** session using the [documented desktop link](https://support.claude.com/en/articles/14729294-open-claude-desktop-with-a-link). Confirm that the original page shows both steps and no download starts. Also check a blocked tab and a missing app. Neither case should claim a successful connection.

Use a browser test which intercepts both destinations when testing the site. Confirm the text file from the pinned revision matches the full prompt shown on the page. An intercepted request does not verify an actual Claude session, login or real-money execution.

## Removing the app

Check for existing orders and positions on Coinbase before shutting down an active process. Only the owner should revoke account access or remove credentials. Closing the browser does not stop the service. Once the service is stopped and the owner has reviewed any retained data, the owner can remove the new application folder. Leave any previous profile or other project files untouched.
