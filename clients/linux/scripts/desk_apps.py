"""Local XDG desktop catalogue. Never interpret a command line from the model."""
from dataclasses import dataclass
from pathlib import Path
import os
import re
from urllib.parse import urlsplit


def normal(value):
    return " ".join(re.findall(r"[^\W_]+", value.casefold()))


@dataclass(frozen=True)
class App:
    id: str
    name: str
    names: frozenset
    info: object
    local_only: bool

    @classmethod
    def read(cls, info):
        key, name = info.get_id(), info.get_display_name()
        if not key or not name or not key.endswith(".desktop") or not info.should_show():
            return
        exe = Path(info.get_executable() or "").name
        stem = key.removesuffix(".desktop")
        aliases = {name, info.get_name(), stem, stem.split(".")[-1],
                   info.get_string("StartupWMClass") or ""}
        # Shared runtimes are not application identities.
        if exe and exe not in {"env","flatpak","snap","sh","bash","python3","java","electron"}:
            aliases.add(exe)
        cats = set((info.get_categories() or "").split(";"))
        local = (info.get_boolean("Terminal") or "TerminalEmulator" in cats or
                 key.startswith("kali-") or any(c.startswith("kali-") for c in cats)
                 or bool(cats & {"Security","RemoteAccess"}) or not exe)
        return cls(key, name, frozenset(normal(n) for n in aliases if normal(n)),info,local)

    def launch(self, url="", *, local=False, context=None):
        if self.local_only and not local:
            return False
        if context is None:
            from gi.repository import Gio
            context = Gio.AppLaunchContext()
        for key in os.environ:
            if key.startswith(("FRIDAY_","GEMINI_","GROQ_")) or key.endswith(("_TOKEN","_PASSWORD","_SECRET","_API_KEY")):
                context.unsetenv(key)
        if url:
            try:
                parsed = urlsplit(url)
                if (parsed.scheme not in {"http","https"} or not parsed.hostname or parsed.username
                        or parsed.password or any(c.isspace() for c in url) or not self.info.supports_uris()
                        or "WebBrowser" not in (self.info.get_categories() or "").split(";")):
                    return False
                return self.info.launch_uris([url],context)
            except ValueError:
                return False
        return self.info.launch([],context)


def catalogue(infos=None):
    if infos is None:
        from gi.repository import Gio
        infos = Gio.AppInfo.get_all()
    apps = {}
    for info in infos:
        try:
            app = App.read(info)
            if app:
                apps[app.id] = app
        except (AttributeError,TypeError,ValueError):
            continue
    return sorted(apps.values(),key=lambda a:(a.name.casefold(),a.id))


def matches(apps, query):
    q = normal(query)
    if not q:
        return apps if not query.strip() else []
    exact = [a for a in apps if a.id.casefold() == query.strip().casefold()]
    if exact:
        return exact
    exact = [a for a in apps if q in a.names]
    if exact:
        return exact
    return [a for a in apps if any(q in n for n in a.names)]


def resolve_app(apps, query):
    if (not query.strip() or query.strip().startswith("-") or not query.isprintable()
            or any(c in query for c in ";/|$<>"+chr(92)+chr(96))):
        return
    found = matches(apps,query)
    prefixes = [a for a in found if normal(a.name).startswith(normal(query)+" ")]
    if len(prefixes) == 1 and not any(normal(query) in a.names for a in found):
        return prefixes[0]
    if len(found) == 1:
        a = found[0]
        if a.id.casefold() == query.strip().casefold() or normal(query) in a.names:
            return a


def move_binding(direction):
    from gi.repository import Gio
    if direction not in {"left","right"}:
        return ""
    schema = "org.gnome.desktop.wm.keybindings"
    source = Gio.SettingsSchemaSource.get_default()
    key = "move-to-monitor-"+direction
    entry = source.lookup(schema,True) if source else None
    if entry and entry.has_key(key):
        return next((s for s in Gio.Settings.new(schema).get_strv(key) if s and s != "disabled"),"")
    return ""


if __name__ == "__main__":
    for app in catalogue():
        print(f'{app.name}\t{app.id}\t{"local only" if app.local_only else "launch"}')
