"""Create, reopen and check a private D07 bundle before making it visible."""
from html import escape
import os
from pathlib import Path
from tempfile import TemporaryDirectory
from textwrap import wrap
import uuid

from desk_studio import Scene, SOURCES, PARTS, NOTES, SHOTS


def picture(study, part, angle):
    import cairo
    import io
    scene = Scene()
    scene.study,scene.part,scene.phase = study,part,angle
    surface = cairo.ImageSurface(cairo.FORMAT_RGB24,900,430)
    ctx = cairo.Context(surface)
    ctx.set_source_rgb(.04,.07,.13)
    ctx.paint()
    scene.paint(ctx,900,430,1,.2)
    data = io.BytesIO()
    surface.write_to_png(data)
    data.seek(0)
    return data


def pdf(path, lines):
    import cairo
    canvas = cairo.PDFSurface(str(path),612,792)
    ctx = cairo.Context(canvas)
    y = 54
    for i,line in enumerate(lines):
        link = line.startswith("https://")
        size = 18 if i==0 else 13 if i in (1,4,8,12) else 8 if link else 11
        ctx.select_font_face("DejaVu Sans",0, int(size>=13))
        ctx.set_font_size(size)
        ctx.set_source_rgb(*((.01,.38,.41) if size==13 or link else (.06,.14,.22)))
        for chunk in wrap(line, width=58 if i==0 else 112 if link else 76):
            if ctx.text_extents(chunk).width > 528 or y>756:
                raise ValueError("PDF overflow")
            ctx.move_to(42,y)
            ctx.show_text(chunk)
            y += size+6
        y += 5
    ctx.show_page()
    canvas.finish()


def slides(path,study,lines):
    from pptx import Presentation
    from pptx.util import Inches, Pt
    from pptx.dml.color import RGBColor
    deck = Presentation()
    deck.slide_width,deck.slide_height = Inches(13.333), Inches(7.5)
    def page(title):
        slide = deck.slides.add_slide(deck.slide_layouts[6])
        slide.background.fill.solid()
        slide.background.fill.fore_color.rgb = RGBColor.from_string("0A1221")
        label(slide, title,.7,.48,12,1.1,29,"68E0CE")
        return slide
    def label(slide,text,x,y,w,h,size,color="F2F6FF"):
        box = slide.shapes.add_textbox(Inches(x),Inches(y),Inches(w),Inches(h))
        frame = box.text_frame
        frame.word_wrap = True
        frame.text = text
        for para in frame.paragraphs:
            para.font.name = "DejaVu Sans"
            para.font.size = Pt(size)
            para.font.color.rgb = RGBColor.from_string(color)
    slide = page(lines[0])
    label(slide,lines[1],.7,1.85,12,.7,23)
    label(slide,lines[2]+" "+lines[3],.7,2.8,11.9,2,19)
    label(slide,lines[4],.7,5,12,.6,16,"68E0CE")
    for i,line in enumerate(lines[5:8]):
        label(slide,line,.7+i*4.05,5.8,4,.8,18)
    if study.supported:
        for title,part,angle in SHOTS:
            slide = page(title)
            slide.shapes.add_picture(picture(study,part,angle), Inches(.55), Inches(1.8), width=Inches(8))
            label(slide,PARTS[part],8.85,2.2,4,1,21,"FFBE58")
            label(slide,NOTES[part],8.85,3.25,3.8,2.4,18)
    slide = page(lines[8])
    for i,line in enumerate(lines[9:12]):
        label(slide,line,.7,2+i*1.25,12,1,20)
    slide = page(lines[12])
    for i,(title,url,note) in enumerate(SOURCES):
        label(slide,title,.7,1.75+i*2.5,12,.6,19)
        label(slide,note,.7,2.45+i*2.5,12,.65,16)
        label(slide,url,.7,3.22+i*2.5,12,.8,11,"68E0CE")
    deck.save(path)


def render(root, study):
    from docx import Document
    from openpyxl import Workbook
    from openpyxl.styles import Font
    import base64
    lines = study.report()
    doc = Document()
    book = Workbook()
    sheet = book.active
    sheet.title = "Evidence"
    sheet.column_dimensions["A"].width = 115
    html = ['<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width">',
            '<title>FRIDAY · Motion study</title><style>body{background:#091324;color:#e6eefb;max-width:850px;margin:auto;padding:5%;font:18px/1.5 system-ui;overflow-wrap:anywhere}a,h2{color:#6ce1cc}img{width:100%}</style>']
    report = []
    for i,line in enumerate(lines):
        level = 1 if i==0 else 2 if i in (1,4,8,12) else 0
        if level:
            doc.add_heading(line,level)
        else:
            doc.add_paragraph(line)
        report.append("#"*level+" "+line if level else line)
        sheet.append([line])
        cell = sheet.cell(i+1,1)
        if level:
            cell.font = Font(bold=True,color="006566")
        tag = f"h{level}" if level else "p"
        content = escape(line)
        if line.startswith("https://"):
            content = f'<a href="{content}">{content}</a>'
            cell.hyperlink = line
        html.append(f"<{tag}>{content}</{tag}>")
    if study.supported:
        for title,part,angle in SHOTS:
            img = base64.b64encode(picture(study,part,angle).getvalue()).decode()
            html.append(f'<h2>{title}</h2><img alt="{PARTS[part]}" src="data:image/png;base64,{img}"><p>{NOTES[part]}</p>')
    numeric = book.create_sheet("Designs")
    numeric.append(["Design","Radius (mm)","Rod (mm)","Stroke (mm)","Rigid rod"])
    for column in "ABCDE":
        numeric.column_dimensions[column].width = 18
    for row in study.compare():
        numeric.append(row)
    doc.save(root/"study.docx")
    book.save(root/"study.xlsx")
    (root/"study.md").write_text("\n\n".join(report)+"\n", encoding="utf-8")
    (root/"study.html").write_text("\n".join(html), encoding="utf-8")
    pdf(root/"study.pdf", lines)
    slides(root/"study.pptx",study,lines)


def validate(root, study):
    from docx import Document
    from openpyxl import load_workbook
    from pptx import Presentation
    from pypdf import PdfReader
    book = load_workbook(root/"study.xlsx",read_only=True)
    try:
        if list(book["Designs"].values)[1:] != study.compare():
            raise ValueError("Unexpected worksheet measurements")
        rows = [row[0] for row in book["Evidence"].values]
    finally:
        book.close()
    deck = Presentation(root/"study.pptx")
    texts = {"docx":" ".join(p.text for p in Document(root/"study.docx").paragraphs),
             "xlsx":" ".join(rows),
             "pptx":" ".join(shape.text for s in deck.slides for shape in s.shapes if shape.has_text_frame),
             "pdf":" ".join(p.extract_text() for p in PdfReader(root/"study.pdf").pages),
             "html":(root/"study.html").read_text(),
             "md":(root/"study.md").read_text()}
    for fmt,text in texts.items():
        for expected in [study.evidence()[0],*study.report()[5:8],*(s[0] for s in SOURCES)]:
            if expected not in " ".join(text.split()):
                raise ValueError(f"{fmt} missing {expected}")


def export(study, parent, fence=None):
    parent = Path(parent)
    parent.mkdir(parents=True,exist_ok=True,mode=0o700)
    with TemporaryDirectory(dir=parent) as tmp:
        root = Path(tmp)/"bundle"
        root.mkdir(mode=0o700)
        if fence:
            fence.check()
        render(root,study)
        validate(root,study)
        if fence:
            fence.check()
        result = parent/("study-"+uuid.uuid4().hex[:12])
        os.rename(root,result)
        return result
