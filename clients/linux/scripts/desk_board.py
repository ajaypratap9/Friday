"""Public D04 canvas. Never include the camera preview on external displays."""
from math import pi
from desk_studio import PARTS, Scene
from desk_gestures import REACH


def draw(ctx, w, h, pointer, board, screen, active, samples=None, keyboard=False, scene=None):
    def color(code, opacity=1):
        ctx.set_source_rgba(*[int(code[i:i+2],16)/255 for i in (0,2,4)],opacity)

    def label(text, x, y, size=13, tone="a0afc5", align=0, bold=False):
        ctx.select_font_face("DejaVu Sans",0,int(bold))
        ctx.set_font_size(size)
        e = ctx.text_extents(text)
        ctx.move_to(x-e.x_bearing-e.width*align, y-e.y_bearing-e.height/2)
        color(tone)
        ctx.show_text(text)

    def ring(x,y,r,tone,width=0,alpha=1):
        ctx.arc(x,y,r,0,2*pi)
        color(tone,alpha)
        if width:
            ctx.set_line_width(width)
            ctx.stroke()
        else:
            ctx.fill()

    def line(x,y,u,v,tone,width=1,alpha=1):
        ctx.move_to(x,y)
        ctx.line_to(u,v)
        color(tone,alpha)
        ctx.set_line_width(width)
        ctx.stroke()

    color("0a101c")
    ctx.paint()
    if w < 390 or h < 260:
        label("Enlarge the practice board",w/2,h/2,12,align=.5)
        return
    mint,red,white = "70e1cd","ff495b","f0f5ff"
    for x in range(16,w,24):
        for y in range(64,h-38,24):
            ctx.rectangle(x,y,1.6,1.6)
    color("405676",.55)
    ctx.fill()
    line(0,48,w,48,"243148")
    line(0,h-39,w,h-39,"243148")
    label("FRIDAY",20,24,14,white,bold=True)
    label(f" /   {screen+1:02}    "+("MODEL" if pointer.viewer else "PRACTICE"),86,24,12)
    attempts,hits = (board.keys,board.key_hits) if keyboard else (board.attempts,board.hits)
    destination = attempts % board.count
    status = ("PREVIEW" if pointer.viewer else "KEYBOARD") if keyboard else ("ARMED" if pointer.armed else "PASSIVE")
    tone = red if pointer.armed else mint
    ring(w-111,24,4,tone)
    label(status,w-18,24,12,tone,1,True)
    if w > 630 and not pointer.viewer and samples is None:
        label(f"{hits} hits    /    {attempts} of 50", w/2,24,13,white,.5,True)
        line(0,48,w*attempts/50,48,mint,2)
    if pointer.viewer:
        scene = scene or Scene()
        if scene.study.supported:
            ctx.save()
            ctx.translate(0,48)
            scene.paint(ctx,w,h-87,pointer.zoom,pointer.yaw)
            ctx.restore()
            label(f"{chr(65+scene.study.revision)}   /   {PARTS[scene.part]}",20,69,12,"fbc76b",bold=True)
            if w>600:
                label("City Tech · p. 4    /    JHU · p. 1", w/2, h-55, 11, "92a7bf", .5)
            label(f"Stroke {scene.study.figures[-1][1]} mm", w-18,69,12,white,1)
        else:
            label("UNVERIFIED",w/2,h/2-18,18,"fbc76b",.5,True)
            label("An animation cannot prove a net energy gain.",w/2,h/2+14,13,white,.5)
    elif samples is not None:
        if screen == active:
            for i,(u,v) in enumerate(REACH):
                x,y = u*w,v*h
                ring(x,y,15,mint if i <= len(samples) else "475979",2)
                label(str(i+1),x,y,12,white,.5,True)
                if i == len(samples):
                    ring(x,y,22,mint,2)
    elif attempts >= 50:
        label(f"{hits} of 50",w/2,h/2,36,mint,.5,True)
    elif destination == screen:
        u,v = board.position(attempts) if keyboard else board.target
        if not keyboard:
            line(w-14,68,w-14,h-59,"31435c",3)
            ring(w-14,68+(.5+board.offset/.18)*(h-127),5,mint)
        x,y = u*w,v*h
        ring(x,y,32,mint,1,.28)
        ring(x,y,20,mint,0,.18)
        ring(x,y,20,mint,2)
        ring(x,y,5,mint)
        for dx,dy in ((-1,0),(0,-1),(1,0),(0,1)):
            line(x+dx*24,y+dy*24,x+dx*36,y+dy*36,mint,1.5)
        label(f"{attempts+1:02}",x,y+49,12,mint,.5,True)
    else:
        label(f"Target on screen {destination+1:02}", w/2,h/2,19,white,.5,True)

    if active == screen and not (pointer.viewer and keyboard):
        point = board.keyboard if keyboard else pointer.point
        if samples is not None and pointer.raw:
            ring(w*pointer.raw[0],h*pointer.raw[1],6,"fbc76b",1.5)
        if point:
            x,y = w*point[0],h*point[1]
            if pointer.viewer and pointer.other_tip:
                u,v = w*pointer.other_tip[0],h*pointer.other_tip[1]
                line(x,y,u,v,white,1,.35)
                ring(u,v,16,mint,0,.16)
                ring(u,v,11,mint,2)
                ring(u,v,5,mint)
                ring(u,v,2,white)
            for radius,alpha in [(25,.07),(18,.12),(11,.22)]:
                ring(x,y,radius,red,0,alpha)
            ring(x,y,16 if pointer.down else 11,red,2)
            ring(x,y,5,red)
            ring(x,y,2,white)
            if pointer.dragging:
                ring(x,y,22,"fec771",3)
                ring(x,y,9,"fec771")
        if board.token and board.token[0] == screen and not pointer.dragging and not pointer.viewer:
            x,y = board.token[1]
            ring(w*x,h*y,11,"fec771",2)
    left = ("Model preview" if pointer.viewer else "Arrow keys · Enter") if keyboard else pointer.state
    if screen != active:
        left = f"Pointer on screen {active+1:02}"
    label(left,20,h-19,13,white,bold=True)
    right = (f"Zoom   {pointer.zoom:.0%}" if pointer.viewer else
             f"Reach   {len(samples)+1} / 5" if samples is not None else
             board.feedback or ("Enter to select" if keyboard else "Pinch to select"))
    label(right,w-20,h-19,13,mint,1)
