"""Cairo monitor map and temporary identity overlay. No screenshots or user text."""
import math


def role_label(layout, screen):
    assigned = [k.title() for k,v in layout.roles.items() if v == screen["connector"]]
    return " + ".join(assigned) or "Available"


def paint(ctx, width, height, layout, identify=None, remaining=1.0):
    def color(code, alpha=1.0):
        ctx.set_source_rgba(*[int(code[i:i+2], 16)/255 for i in (0,2,4)], alpha)

    def text(label, x, y, size, tone="f5f7ff", align="center", bold=False, limit=None):
        ctx.select_font_face("DejaVu Sans", 0, 1 if bold else 0)
        ctx.set_font_size(size)
        ext = ctx.text_extents(label)
        if limit and ext.width > limit:
            return
        offset = {"left": 0, "center": .5, "right": 1}[align]
        ctx.move_to(x-ext.width*offset-ext.x_bearing, y-ext.height/2-ext.y_bearing)
        color(tone)
        ctx.show_text(label)

    def panel(x, y, w, h, tone):
        radius = min(10, w/5, h/5)
        ctx.new_sub_path()
        for i,(cx,cy) in enumerate(((x+w-radius,y+radius),(x+w-radius,y+h-radius),
                                    (x+radius,y+h-radius),(x+radius,y+radius))):
            ctx.arc(cx,cy,radius,(i-1)*math.pi/2,i*math.pi/2)
        ctx.close_path()
        color("121d2c")
        ctx.fill_preserve()
        color(tone, .08)
        ctx.fill_preserve()
        ctx.set_line_width(2)
        color(tone)
        ctx.stroke()

    color("0c111b")
    ctx.paint()
    for x in range(12,width,24):
        for y in range(12,height,24):
            ctx.rectangle(x,y,1.3,1.3)
    color("36425a",.65)
    ctx.fill()
    if width < 90 or height < 70:
        return
    screens = layout.screens
    if identify is not None:
        s = screens[identify]
        size = min(width, height)
        text(f"{identify+1:02}",width/2,height*.4,size*.32,bold=True)
        text(role_label(layout,s),width/2,height*.68,size*.055,"84e1d6",bold=True)
        text(" + ".join(s["outputs"]),width/2,height*.78,size*.034,"b3c0d1",limit=width-20)
        color("ff5b64")
        ctx.set_line_width(12)
        ctx.set_dash([max(.001, (width+height)*2*remaining), (width+height)*2])
        ctx.rectangle(0,0,width,height)
        ctx.stroke()
        return
    if not screens:
        text("Waiting for a verified layout",width/2,height/2,15,"c1cbd9",limit=width-10)
        return
    if width > 325:
        text("FRIDAY   /   SCREEN MAP",20,23,12,"e2ebf5","left",True)
        text(f"REV  {layout.revision:02}",width-20,23,12,"9cafc6","right",True)
    x0 = min(s["lx"] for s in screens)
    y0 = min(s["ly"] for s in screens)
    dx = max(s["lx"]+s["logical_w"] for s in screens)-x0
    dy = max(s["ly"]+s["logical_h"] for s in screens)-y0
    factor = min((width-42)/dx,(height-64)/dy)
    for i,s in enumerate(screens):
        x = (s["lx"]-x0)*factor + (width-dx*factor)/2
        y = (s["ly"]-y0)*factor + (height-dy*factor)/2 + 9
        w,h = s["logical_w"]*factor, s["logical_h"]*factor
        if min(w,h) < 12:
            continue
        tone = ("ff737d" if layout.roles["controls"] == s["connector"] else
                "78e1d0" if layout.roles["preview"] == s["connector"] else "a8bed8")
        panel(x+4,y+4,w-8,h-8,tone)
        num = min(50,h*.25,w*.4)
        text(f"{i+1:02}",x+w/2,y+h*.37,num,tone,bold=True,limit=w-12)
        if h > 65:
            text(role_label(layout,s),x+w/2,y+h*.61,min(20,h*.11),bold=True,limit=w-18)
        if h > 95:
            label = f'{s["logical_w"]} × {s["logical_h"]}   ·   {s["scale"]:.0%}'
            text(label,x+w/2,y+h*.79,min(14,h*.09),"b3c5da",limit=w-22)
        if h > 150 and w > 145:
            title = "MIRRORED" if len(s["outputs"]) > 1 else ("PRIMARY" if s["primary"] else s["connector"])
            text(title,x+16,y+21,10,"b3c5da","left",True,w-34)
