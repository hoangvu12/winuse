## The user's words (verbatim)

> I want you to research about this, so currently winuse primary goal is to do everything on the background without taking control of the users right
>
> But currently there are still a lot of things we dont do that, so I want you to research how we can make everything to be on background
>
> My cracked software engineer friend said he could do that so yeah, I wonder if we can do sth similar?

> just research it, dont care about the researches that we've done before, i dont care what the tech of the other friend do, jsut research it

> we will not doing anything such as VM or sth similar, all must happen in the same machine, im not gonna spawn a vm just for that, yk what i mean? also we  would want to control our machine as it has all our data no?

## Context from the lead

winuse is a Go CLI that lets AI agents drive Windows desktop apps and Chromium browsers on the user's own Windows 11 Pro desktop (10.0.26200) while the user keeps working. Source: `D:\src\winuse` (branch `main`, v0.9.2; `internal/` holds the native layer: `uia`, `win`, `keys`, `cdp`, `browser`, `helper`, `wgc`, ...). What it does today is described in the installed skill: `C:\Users\ADMIN\.agents\skills\winuse\SKILL.md` and `references\headed.md`, `references\input.md`, `references\windows.md`, `references\shell.md`, `references\browser.md` next to it.

Today, "Headless" Actions (the default) leave the pointer, keyboard and foreground alone. They use UI Automation patterns (Invoke, Toggle, Select, ExpandCollapse, Value, Scroll), window messages, non-activating window placement and CDP for browser pages. "Headed" Actions bring the Window to the foreground and use the real pointer and keyboard (SendInput). These are Headed today:
- hover and drag in desktop apps
- `@x,y` points with no Element: canvases, games, custom-drawn Qt/Java views
- double, right and middle clicks outside Chromium
- keys and text where no Headless route exists
- `maximize-window` and Raise
- WPF context menus
- the shell: Start, the tray, quick settings
- minimized browser, Electron and Store apps
- IME composition

Administrator windows are unreachable in any mode.

**The target is the user's own machine, apps and data.** The user has ruled out VMs, Windows Sandbox and anything like them. A design whose main idea is a separate environment that runs copies of the user's apps does not answer the question. My reading, which the user has not confirmed: a separate session or desktop on the same machine (an RDP child session, a CreateDesktop desktop) is not banned by name. But it cannot reach the Windows the user already has open, and the user wants winuse to operate those. So the core of a design must work on the user's existing, already-running apps and logged-in state. If you still use a separate session as a side part, say plainly what it cannot reach.

The user asked for **fresh research**. Do not read `D:\src\winuse\.scratch\` or `D:\src\winuse\.notes\`: they hold earlier research, which the user wants set aside. You may read the source and `docs/adr/` to learn what winuse does today. Do not take their claims about what is "impossible" as given; check them yourself. Ignore the friend: the user does not care how the friend did it.

Evidence rules:
- Use primary sources: Microsoft Learn and Win32 docs, SDK headers, Chromium/Electron/Node/Qt/WPF source, and first-party repos.
- Tag every claim: [D] docs, [C] source code read, [M] measured on this PC, [I] inference.
- The user is working on this PC right now. Small probes are allowed, but **only against processes your probe starts itself**. Never inject real or synthetic input to the screen: no SendInput, no touch or pen injection, no SetCursorPos, no SwitchDesktop, nothing that could take the user's foreground or move their pointer. Never attach to or modify the user's running apps.
- Put probe scripts and output in `%TEMP%\winuse-bg-council\<your-name>\` and close every process you start. A claim you could not measure safely gets an [I] tag plus one line on how to measure it.
- Read-only on the repo: change no files there and do not commit.

If the lead's context conflicts with the user's words, follow the user's words and report the conflict.
