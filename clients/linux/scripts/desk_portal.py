"""One non-persistent, user-selected XDG RemoteDesktop + ScreenCast session."""
import secrets
import time

if __package__:
    from .desk_safety import LocalStop
else:
    from desk_safety import LocalStop

BUS = "org.freedesktop.portal.Desktop"
ROOT = "/org/freedesktop/portal/desktop"
PREFIX = "org.freedesktop.portal."


def match_streams(streams, layout):
    granted = {}
    for node, props in streams:
        box = tuple(props.get("position",())) + tuple(props.get("size",()))
        options = [s for s in layout if (s["lx"],s["ly"],s["logical_w"],s["logical_h"]) == box]
        if (props.get("source_type",1) != 1 or len(options) != 1 or len(options[0]["outputs"]) != 1
                or not 0 < int(node) < 2**32 or options[0]["connector"] in granted):
            raise LocalStop("Unverified portal source")
        screen = options[0]
        granted[screen["connector"]] = dict(screen,stream_path=int(node),serial=props.get("pipewire-serial"))
    if not granted:
        raise LocalStop("No monitor selected")
    return granted


class Portal:
    def __init__(self,bus,check):
        import dbus
        from gi.repository import GLib
        self.dbus,self.bus,self.check = dbus,bus,check
        self.context = GLib.MainContext.default()
        obj = bus.get_object(BUS,ROOT)
        self.rd = dbus.Interface(obj,PREFIX+"RemoteDesktop")
        self.sc = dbus.Interface(obj,PREFIX+"ScreenCast")
        self.session = self.signal = None
        self.closed = False

    def dispatch(self):
        for _ in range(32):
            if not self.context.pending():
                break
            self.context.iteration(False)
        self.check()
        if self.closed:
            raise LocalStop("Portal revoked")

    def _request(self, method, *args, **options):
        token = "friday"+secrets.token_hex(12)
        sender = self.bus.get_unique_name()[1:].replace(".","_")
        path = f"{ROOT}/request/{sender}/{token}"
        answers = []
        sub = self.bus.add_signal_receiver(lambda code,result:answers.append((code,result)),
            "Response",PREFIX+"Request",bus_name=BUS,path=path)
        try:
            actual = method(*args,dict(options,handle_token=token),timeout=3)
            if actual != path:
                raise LocalStop("Unexpected portal request")
            deadline = time.monotonic()+60
            while not answers:
                self.dispatch()
                if time.monotonic() >= deadline:
                    raise LocalStop("Portal timeout")
                time.sleep(.015)
            code,result = answers[0]
            if code:
                raise LocalStop("Permission declined")
            return result
        finally:
            sub.remove()
            if not answers:
                try:
                    self.bus.get_object(BUS,path,introspect=False).Close(dbus_interface=PREFIX+"Request",timeout=.5)
                except Exception:
                    pass

    def open(self,layout):
        db = self.dbus
        reply = self._request(self.rd.CreateSession,session_handle_token="friday"+secrets.token_hex(12))
        self.session = db.ObjectPath(reply["session_handle"])
        self.signal = self.bus.add_signal_receiver(self._closed,"Closed",PREFIX+"Session",bus_name=BUS,path=self.session)
        self._request(self.rd.SelectDevices,self.session,types=db.UInt32(3))
        self._request(self.sc.SelectSources,self.session,types=db.UInt32(1),multiple=db.Boolean(True),
                      cursor_mode=db.UInt32(2))
        result = self._request(self.rd.Start,self.session,"")
        if int(result.get("devices",0)) & 3 != 3:
            raise LocalStop("Input was not granted")
        return match_streams(result.get("streams",[]),layout)

    def _closed(self,*args):
        self.closed = True

    def stream(self,gst,screen):
        self.dispatch()
        pipe = gst.parse_launch("pipewiresrc name=source do-timestamp=true ! videoconvert ! "
                                "video/x-raw,format=RGB ! appsink name=sink sync=false "
                                "emit-signals=false max-buffers=1 drop=true")
        src = pipe.get_by_name("source")
        if screen["serial"] is not None:
            src.set_property("target-object",str(int(screen["serial"])))
        else:
            src.set_property("path",str(screen["stream_path"]))
        fd = self.sc.OpenPipeWireRemote(self.session,{},timeout=3).take()
        screen["fd"] = fd
        src.set_property("fd",fd)
        screen.update(pipe=pipe,sink=pipe.get_by_name("sink"))
        if pipe.set_state(gst.State.PLAYING) == gst.StateChangeReturn.FAILURE:
            raise LocalStop("PipeWire unavailable")

    def send(self,kind,code,down):
        fn = {"key":self.rd.NotifyKeyboardKeysym,"button":self.rd.NotifyPointerButton}[kind]
        fn(self.session,{},self.dbus.Int32(code),self.dbus.UInt32(int(down)),timeout=.5)

    def move(self,stream,x,y):
        self.rd.NotifyPointerMotionAbsolute(self.session,{},self.dbus.UInt32(stream),float(x),float(y),timeout=.5)

    def scroll(self,delta):
        self.rd.NotifyPointerAxisDiscrete(self.session,{},self.dbus.UInt32(0),self.dbus.Int32(delta),timeout=.5)

    def close(self):
        if self.signal:
            self.signal.remove()
            self.signal = None
        if self.session and not self.closed:
            self.closed = True
            self.bus.get_object(BUS,self.session,introspect=False).Close(dbus_interface=PREFIX+"Session",timeout=1)
