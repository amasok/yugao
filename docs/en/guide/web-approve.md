# Approve in the browser

[日本語](../../guide/web-approve.md)

**What you get**: you approve opening a pull request, sending replies, merging and so on in the browser. Each approval checks it is you, with Touch ID or the like.

**What you need**: a Mac with Touch ID, or a FIDO2 security key, and a browser on the same computer (it does not work from a phone).

## 1. Turn it on

Write this in `~/.config/yugao/config.toml` (make the file if there is none).

```toml
[web_approval]
enabled = true
```

## 2. Register a key

Only the first time.

1. Open `yugao`, press `R` for the repositories, then `W`.
2. Press `a`. It asks whether you turned browser automation off; check, then press `y`.
3. The browser opens. Press "1. Create a key", then "2. Check with the key created", and touch Touch ID for each.
4. Go back to yugao. Press `y` **only if the system's fingerprint prompt showed and you touched it yourself**.

For 10 seconds after the browser opens, `y` does nothing. It gives you time to notice a break-in.

## 3. Approve

1. Run this in the repository. The browser opens.

   ```sh
   yugao web
   ```

   Outside a repository, it covers [every registered one](many-repos.md).
2. Open a screen from the list and read it. A screen you have not opened cannot be approved.
3. Choose what to approve, press "Approve the chosen screens with Touch ID", and touch Touch ID.

It stops after 15 minutes of nothing, or with `ctrl+c`.

## If it does not work

- **It says approving in the browser is off**: the setting of step 1 is missing. It is off, too, when other people can write to the settings file.
- **It refuses because there is no key**: register one as in step 2.
- **"a request broke into the registration"**: for example, you reloaded the page. Start again from `a`.
- **It says not every screen has been opened on this page**: open the one it names, read it, and approve again. Open them again after you reload the page, too.
- **Something is under "Approve in the TUI"**: it cannot be approved in the browser. Open it in `yugao`.

In detail: [Approving in the browser](../web.md)
