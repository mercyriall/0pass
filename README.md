# 0pass

A terminal password manager with spaces, linked cards and a separate notebook. Credentials and notes share one age-encrypted file. Each section has its own tags.

## Start

From the repository root, use Go 1.26.3 or later.

```sh
go build .
./0pass
```

On macOS, run `sh build-mac.sh` instead of `go build .` for Touch ID. This requires Xcode Command Line Tools. On Windows, run `.\0pass.exe`.

Choose a unique master password of at least 16 characters. Keep an offline recovery copy. Touch ID is optional and local to your Mac. Use `./0pass password` for manual unlock.

## Releases and updates

Push a stable tag such as `v0.1.0` to publish a GitHub release. GitHub Actions embeds the tag and repository in each binary. After the first release, run `sh install.sh OWNER/0pass` or `.\install.ps1 OWNER/0pass` from this checkout.

On `main`, review `git status` before running `./release.sh v0.1.1 "Improve navigation"`. The script stages all changes, commits them if needed, and pushes the branch and tag together. Omit the message to use `Release v0.1.1`.

Release builds check the public repository's latest stable release in the background when the vault opens. Press `u` when an update appears, then `y` to exit and install it, or `Esc` to skip it. The download must match the release asset's size and SHA-256 digest.

Use `0pass version` to see the installed version or `0pass update` to check manually. Set `ZEROPASS_NO_UPDATE_CHECK=1` to skip background checks. Local development builds report `dev` and do not check for updates.

## Navigate

| Keys | Action |
| --- | --- |
| `1` / `2`, `Tab` | Switch sections outside the editor |
| `↑ ↓`, `→`, `←` / `Esc` | Select, open, go back |
| `s`, `n`, `d` | Create space, create card, delete selection |
| `/`, `t` | Search or filter by tag |
| `Shift+←/→` | Switch label, value and parent in `Name<Parent>` |
| `Tab` on Name, Space or Tags | Choose an existing item |
| `Ctrl+G` | Find linked cards or add a child |
| `Ctrl+N`, `Ctrl+R` | Insert or move a row |
| `Ctrl+P`, `Ctrl+C`, `Ctrl+U` | Mask field, copy value, clear cell |
| `Ctrl+S`, `Esc` | Save locally, leave editor |

Save before leaving. The app closes after five idle minutes. Copied secrets may remain on the clipboard.

## Optional sync

Keep `~/.0pass/vault.json.age` in a separate private Git repository. On another device, clone it into `~/.0pass` before first launch. With an upstream branch configured, run `./0pass sync` before and after editing. Only fast-forward merges are allowed. Preserve both encrypted copies if histories diverge.
