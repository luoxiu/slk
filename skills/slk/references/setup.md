# Install, sign in, fix errors

Do this once on each computer.

1. Install it. **With brew, use the full name `luoxiu/tap/slk`**: `gammons/tap/slk` is a different program without these commands.

   ```bash
   # Homebrew (to upgrade: brew update && brew upgrade luoxiu/tap/slk)
   brew install luoxiu/tap/slk
   # or mise (to upgrade: run this again)
   mise use -g github:luoxiu/slk@latest
   # neither: download the package for the platform from https://github.com/luoxiu/slk/releases and put the slk inside it on PATH
   ```

   macOS quarantines a package downloaded with a browser and refuses to run it, because slk isn't notarized by Apple. After unpacking, run `xattr -d com.apple.quarantine <path>/slk` once. Installing with brew or mise avoids this.

   `slk --version` should then include `-agent`, like `slk 0.64.1-agent.7`.
   `mise ERROR No version is set for shim: slk` means it's installed but not set as the global version (for example, it was only ever run with `mise exec`). Run the `mise use -g` line above again.

2. Sign in. The user has to run this in their own terminal. Don't run it for them: it's interactive, and macOS asks once for their computer's password to open the keychain.

   ```bash
   slk --add-workspace            # import from the Slack desktop app, which must be signed in
   slk --add-workspace --browser  # no desktop app: import from a browser session
   ```

   On macOS, signed releases then keep the token and cookie in the keychain (service name `slk`). Only an slk with the same signature can read them, and later commands and upgrades don't prompt.
   `~/.local/share/slk/tokens/` keeps only things like the workspace name. After upgrading from an older version, the first command moves the plaintext session into the keychain by itself.
   Linux, and unsigned builds from source, still keep the session in files in that folder. Don't read, print or copy either one.
   `credential_store` in `slk auth test` says which is in use: `keychain` or `file`.

3. If more than one workspace is signed in, set a default. Otherwise every command needs `--workspace`:

   ```bash
   slk --list-workspaces          # shows each workspace's SLUG
   ```

   Add this to `~/.config/slk/config.toml` (slk writes to this file too, so add only these two lines and leave the rest alone):

   ```toml
   [general]
   default_workspace = "your-workspace"
   ```

4. Check it:

   ```bash
   slk auth test
   # {"ok":true,"team_id":"T…","team":"example","user_id":"U…","user":"…","url":"https://example.slack.com/","credential_store":"keychain"}
   ```

   Exit code 2 means not signed in, or the session expired. Ask the user to do step 2 again.
   Exit code 1 with `reading credentials … from the macOS keychain` means the session is still there but can't be read, so don't sign in again.
   `keychain is locked` usually means it ran over SSH: run it in that computer's desktop session. `keychain refused` means this slk is unsigned: switch to a release.
