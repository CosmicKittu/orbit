# What to check on your own laptop

These need your machine, your accounts or your phone, so they could not be tested while Orbit was built. Do the first part, and the rest only when you want that feature.

## First, about five minutes

- [ ] `./install.sh` ends without an error, and <http://127.0.0.1:4747> opens.
- [ ] Your repositories appear on the Projects page. If not, add their folder in Settings.
- [ ] `Meta+Shift+Space` opens a small window, and a thought typed there appears under Ideas.
- [ ] "Resume" on the homepage opens the project in your editor.
- [ ] Start a two-minute session and look elsewhere. A notification says when the time is up.
- [ ] After you log out and in, `orbit status` says that everything works.

## When you turn it on

- [ ] **LeetCode:** a problem you solved shows up after "Check now".
- [ ] **GitHub:** your open pull requests show up in the timeline or on Home.
- [ ] **ActivityWatch:** after 15 minutes of work, the Timeline shows "Time in apps", with the right project.
- [ ] **Browser extension:** after a minute on go.dev, the Timeline shows the page. A page that isn't on your list doesn't.
- [ ] **Android:** a chosen app shows the pause during a focus session. Leave the phone alone for an hour and try again, because some makers stop background apps.
- [ ] **Calendar:** an event today appears on Home.
- [ ] **AI:** "Sort with AI" on the Ideas page shows what it will send, then a sensible result.
- [ ] **Copy on the web:** signing in works, and a thought saved there reaches the laptop within 15 minutes.

## How heavy is it?

```sh
systemctl --user status orbit   # memory and CPU time since it started
```

With 60 repositories it used 26 MB of memory and no CPU time during an idle minute on the test machine.
