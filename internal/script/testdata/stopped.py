import winuse

for command in ("press-esc", "version"):
    try:
        winuse.run(command)
    except winuse.Stopped as e:
        print(e.code, e.exit)
try:
    winuse.run("version")
except Exception:
    print("swallowed")
print("not reached")
