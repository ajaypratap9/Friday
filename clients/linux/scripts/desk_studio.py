"""D07. Local, deterministic slider-crank case and orthographic solid model."""
from dataclasses import dataclass
from math import cos, sin, sqrt, pi, hypot

SOURCES = (
    ("City Tech · Slider-crank experiment, p. 4",
     "https://openlab.citytech.cuny.edu/grahman-eportfolio/files/2018/02/Slider-Crank-Mechanism.pdf#page=4",
     "The experiment links piston stroke to crank length."),
    ("Johns Hopkins · Kinematics lab, p. 1",
     "https://www.ce.jhu.edu/dalrymple/classes/202/Rigid-Body_Kinematics_Lab.pdf#page=1",
     "Measure piston travel between the two extreme positions."),
)
PARTS = ("Crank", "Connecting rod", "Piston", "Guide")
NOTES = ("The rotating pin follows a circle around the fixed shaft.",
         "The pin-to-pin distance stays constant throughout each turn.",
         "The wrist pin moves in a straight line between the dead centres.",
         "The guide constrains the slider to the shaft centreline.")
CLAIMS = ("Stroke equals twice the crank radius", "This mechanism produces energy without input")
REVISIONS = ((24, 96), (32, 96), (32, 128))
SHOTS = (("Full travel", 0, 0), ("Rod at quarter turn", 1, pi/2), ("Return limit", 2, pi))


@dataclass(frozen=True)
class Study:
    revision: int = 0
    claim: int = 0

    @property
    def links(self):
        return REVISIONS[self.revision]

    def pose(self, phase):
        r, length = self.links
        x, y = r*cos(phase), r*sin(phase)
        return x, y, x+sqrt(length**2-y**2)

    @property
    def figures(self):
        r, length = self.links
        return (("Crank radius", r), ("Rod length", length),
                ("Piston stroke", round(self.pose(0)[2]-self.pose(pi)[2])))

    @property
    def supported(self):
        return self.claim == 0 and self.figures[-1][1] == 2*self.links[0]

    def evidence(self):
        if not self.supported:
            return ("Unverified", "Motion alone cannot establish a net energy gain.",
                    "A hidden motor or stored energy can drive the same motion. "
                    "Obtain an independent energy balance over complete cycles.")
        return ("Supported for the ideal inline geometry",
                "At opposite limits the wrist pin is one radius either side of the rod length. "
                "The difference is twice the radius.",
                "An offset guide would change this derivation. Verify alignment and measure both limits.")

    def compare(self):
        rows = []
        for i, (r, length) in enumerate(REVISIONS):
            model = Study(i)
            points = [model.pose(n*pi/180) for n in range(361)]
            error = max(abs(hypot(x-tip,y)-length) for x,y,tip in points)
            travel = [p[2] for p in points]
            rows.append((chr(65+i), r, length, round(max(travel)-min(travel), 3), error < 1e-8))
        return rows

    def report(self):
        verdict, reason, limitation = self.evidence()
        lines = [CLAIMS[self.claim], verdict, reason, limitation,
                 "Design "+chr(65+self.revision)+" / illustrative inputs and calculated travel"]
        lines.extend(f"{key} = {value} mm" for key,value in self.figures)
        lines.append("Same fixture for all designs / one turn in 361 samples")
        lines.extend(f"{name}   R {r}   L {length}   Stroke {travel:g} mm   Rod constraint "
                     + ("passed" if ok else "failed") for name,r,length,travel,ok in self.compare())
        lines.append("Sources for geometry and measurement only")
        for title,url,note in SOURCES:
            lines.extend((title,note,url))
        return lines


class Scene:
    """The same model clock drives every canvas. Dimensions use millimetres."""
    def __init__(self):
        self.study = Study()
        self.part = 0
        self.phase = .7
        self.running = True
        self.speed = 1
        self.cutaway = True

    def advance(self, elapsed):
        if self.running and self.study.supported:
            self.phase = (self.phase + min(max(elapsed,0),.1)*pi*.65*self.speed) % (2*pi)

    def paint(self, ctx, w, h, zoom, yaw):
        if not self.study.supported:
            return
        x,y,slide = self.study.pose(self.phase)
        scale = min(w/260, h/138)*zoom
        angle = .32+yaw
        def project(p):
            u,v,z = p
            u -= 70
            a,b = u*cos(angle)+z*sin(angle), z*cos(angle)-u*sin(angle)
            return w/2+a*scale, h/2-(v*.963-b*.27)*scale, v*.27+b*.963
        faces = []
        def solid(front, back, part, tone):
            n = len(front)
            polys = [front,back]+[[front[i-1],front[i],back[i],back[i-1]] for i in range(n)]
            for i, face in enumerate(polys):
                projected = [project(p) for p in face]
                # Away from an edge-on view, sort by the layer of the linkage.
                # A long sloping rod must stay behind both front pin caps.
                if abs(cos(angle)) > .55:
                    depth = sum(p[2] for p in face)*cos(angle)/len(face)
                else:
                    depth = sum(p[2] for p in projected)/len(face)
                light = (1 if i < 2 else .55+.22*cos((i-2)*2*pi/n))
                rgb = (1,.72,.28) if part == self.part else tone
                faces.append((depth,projected,tuple(light*c for c in rgb)))
        def prism(vertices,z1,z2,part,tone):
            solid([(a,b,z1) for a,b in vertices],[(a,b,z2) for a,b in vertices],part,tone)
        def disk(a,b,r,z1,z2,part,tone):
            prism([(a+r*cos(i*pi/18), b+r*sin(i*pi/18)) for i in range(36)],z1,z2,part,tone)
        def link(a,b,c,d,r,z1,z2,part,tone):
            size = hypot(c-a,d-b)
            u,v = -(d-b)*r/size,(c-a)*r/size
            prism([(a-u,b-v),(c-u,d-v),(c+u,d+v),(a+u,b+v)],z1,z2,part,tone)
        steel,teal,blue = (.40,.54,.70),(.24,.82,.76),(.33,.55,.94)
        disk(0,0,self.study.links[0]+6,-12,-7,-1,(.13,.24,.38))
        link(0,0,x,y,6,-6,0,0,blue)
        disk(0,0,7,-6,3,0,blue)
        link(x,y,slide,0,4,2,7,1,teal)
        for u,v in [(x,y),(slide,0)]:
            disk(u,v,7,1,8,1,teal)
            disk(u,v,3,-7,10,-1,steel)
        link(slide-10,0,slide+10,0,13,-10,0,2,blue)
        left,right = self.study.links[1]-self.study.links[0]-13,sum(self.study.links)+13
        for s in (-1,1):
            link(left,16*s,right,16*s,2,-11,11,3,steel)
        if not self.cutaway:
            link(left,0,right,0,15,11,14,3,steel)
        ctx.save()
        ctx.rectangle(0,0,w,h)
        ctx.clip()
        for depth, pts, color in sorted(faces,key=lambda f:f[0]):
            ctx.move_to(*pts[0][:2])
            for px,py,_ in pts[1:]:
                ctx.line_to(px,py)
            ctx.close_path()
            ctx.set_source_rgb(*color)
            ctx.fill_preserve()
            ctx.set_source_rgba(.05,.10,.16,.34)
            ctx.set_line_width(.6)
            ctx.stroke()
        ctx.restore()
