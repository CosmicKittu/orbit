# Setup

## What the installer does

`./install.sh` builds Orbit if needed and copies these files. It needs no root.

| File | Purpose |
| --- | --- |
| `~/.local/bin/orbit` | The program |
| `~/.config/systemd/user/orbit.service` | Starts it at login |
| `~/.local/share/applications/orbit.desktop` | Orbit in the app menu |
| `~/.local/share/applications/orbit-capture.desktop` | The capture window and its shortcut |

Your data is in `~/.local/share/orbit`: `orbit.db`, a daily copy in `backups/` for seven days, and `spool/` for thoughts saved while Orbit was stopped.

## Run it by hand

```sh
systemctl --user status orbit      # is it running?
systemctl --user restart orbit
journalctl --user -u orbit -f      # the log
orbit daemon                       # run in this terminal instead; stop the service first
```

## Configuration

Most options are on the Settings page. The file `~/.config/orbit/config.toml` is only for what is needed before the database opens. All of it is optional:

```toml
listen = "127.0.0.1:4747"   # must be an address of this computer
data_dir = ""               # empty means ~/.local/share/orbit
activitywatch = "http://127.0.0.1:5600"
phone_port = 4748           # only used while phone sync is on
log_level = "info"          # debug, info, warn or error
```

`ORBIT_LISTEN` and `ORBIT_DATA_DIR` override the file. The systemd service does not see variables from your shell, so use the file for it.

## Turning on the rest

Each of these is optional. The Integrations page shows whether it gets through.

### LeetCode and GitHub

Enter your usernames on the Integrations page. LeetCode has no official API, so that sync can stop working; adding a problem by hand always works. For private GitHub repositories, add a [fine-grained token](https://github.com/settings/personal-access-tokens) with read-only access to Pull requests and Issues.

### Time in apps

Orbit reads [ActivityWatch](https://activitywatch.net). On Plasma with Wayland it needs [awatcher](https://github.com/2e3s/awatcher) to see the active window. The bundle contains both:

```sh
paru -S awatcher-bundle-bin
```

Add it under System Settings, Autostart, and start it once. awatcher marks its Plasma support as partial.

### Browser extension

```sh
make extension
```

Open `chrome://extensions` (or `brave://extensions` and so on), turn on Developer mode, choose "Load unpacked" and pick `extension/dist`. Then press "Connect a browser" on the Integrations page and type the code into the extension. `Alt+Shift+O` opens it.

Firefox only keeps unsigned extensions until it restarts: open `about:debugging`, "This Firefox", "Load Temporary Add-on", and pick `extension/dist/manifest.json`. It has only been tested in Chromium.

What counts as learning is a list in Settings. Pages that aren't on it never leave the browser.

### Android phone

1. On GitHub, open Actions, then Android, then the newest green run, and download `orbit-android`. Unzip it and install `app-debug.apk` on the phone.
2. On the laptop, turn on phone sync on the Integrations page, press "Connect a phone", and scan the code in the app. Both must be on the same Wi-Fi.
3. If the phone can't reach the laptop, its firewall is likely in the way. With ufw: `sudo ufw allow from 192.168.0.0/16 to any port 4748 proto tcp`
4. The app asks for each permission when it is needed. Because it isn't from a store, Android may first want you to open its App info, then the menu, then "Allow restricted settings".

Every build is signed with a throwaway key, so to update you remove the old app first and pair again.

### Google Calendar

In Google Calendar on a computer: Settings, your calendar, "Secret address in iCal format". Paste it on the Integrations page. It only allows reading.

### AI

Get a free key and paste it in Settings, under "AI, if you want it". Read the terms shown there first: Google's free tier uses what you send to improve its products, and people may read it. NVIDIA's free access is for trying things out, and doesn't allow personal or confidential data.

- Google Gemini: <https://aistudio.google.com/apikey>
- NVIDIA: <https://build.nvidia.com/settings/api-keys>

Keys are kept in `~/.local/share/orbit/keys.json`, which only you can read. Never put one in a repository.

## The capture shortcut

The installer registers `Meta+Shift+Space` with KDE Plasma. If nothing happens when you press it:

1. Open System Settings, then Keyboard, then Shortcuts.
2. Find "Orbit: save a thought" and set the keys there. This is also where you change them.
3. If it isn't listed, choose Add New, then Command, and enter the full path, such as `/home/you/.local/bin/orbit capture`.

## Restore a backup

```sh
systemctl --user stop orbit
cd ~/.local/share/orbit
mv orbit.db orbit.db.old && rm -f orbit.db-wal orbit.db-shm
cp backups/orbit-2027-01-31.db orbit.db     # the day you want
systemctl --user start orbit
```

## Delete everything

```sh
./install.sh --uninstall
rm -r ~/.local/share/orbit ~/.config/orbit
```

## Troubleshooting

| What you see | What to do |
| --- | --- |
| "Git has no user.email set" | `git config --global user.email you@example.com` |
| Some of your commits are missing | Add your older addresses in Settings, under "Your other Git addresses" |
| A repository is listed as "not tracked" | It has none of your commits. Press Track on the Integrations page |
| "address already in use" | Another program has port 4747. Set `listen` to another port |
| "Orbit is already running with this data folder" | Stop the service before using `orbit daemon` |
