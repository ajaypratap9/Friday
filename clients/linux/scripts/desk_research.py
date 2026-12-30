"""D07 local companion. Only explicitly selected inputs. No network or code runners."""
import argparse
from collections import Counter
from hashlib import sha256
import json
import math
from pathlib import Path
import re

from desk_studio import Study


def read_data(path, limit=1_000_000):
    if not path.is_file() or path.is_symlink():
        raise ValueError("Select a regular file")
    with path.open("rb") as stream:
        raw = stream.read(limit+1)
    if len(raw)>limit:
        raise ValueError("Input exceeds the size limit")
    return raw


def manifest(folder, repository, commit, license_id, directory):
    if not re.fullmatch(r"https://github\.com/[\w-]+/[\w.-]+",repository,re.ASCII):
        raise ValueError("Select a GitHub repository URL")
    if not re.fullmatch("[0-9a-f]{40}",commit) or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9.+-]{1,63}",license_id):
        raise ValueError("Provide the full commit and a license ID")
    if folder.is_symlink() or not folder.is_dir() or not directory.is_absolute() or directory==Path("/") or ".." in directory.parts:
        raise ValueError("Select a directory and a bounded output location")
    files = {}
    for count,path in enumerate(folder.rglob("*"),1):
        name = path.relative_to(folder).as_posix()
        if count>128 or path.is_symlink():
            raise ValueError("Unexpected link or excessive inventory")
        if path.is_dir():
            continue
        if (len(files)>=64 or ".." in name or not re.fullmatch(r"[A-Za-z0-9_-][A-Za-z0-9./_-]{0,175}\.(md|txt)",name)
                or path.stat().st_mode & 0o111):
            raise ValueError("Only non-executable .md and .txt files can be reviewed")
        raw = read_data(path,256_000)
        if b"\x00" in raw or not raw.decode("utf-8").strip():
            raise ValueError("Nonempty UTF-8 text required")
        files[name] = sha256(raw).hexdigest()
    if "SKILL.md" not in files:
        raise ValueError("Missing SKILL.md")
    return dict(repository=repository,commit=commit,license=license_id,directory=str(directory),file_sha256=files)


def compare(branches):
    if len(branches)!=3 or any(not isinstance(b,dict) for b in branches):
        raise ValueError("Select three branch result files")
    base = branches[0].get("results")
    if not isinstance(base,dict) or not base or any(not isinstance(b.get("results"),dict) or b["results"].keys()!=base.keys() for b in branches):
        raise ValueError("The same fixture names are required for all three branches")
    digest = branches[0].get("fixture_sha256")
    if not isinstance(digest,str) or not re.fullmatch("[a-f0-9]{64}",digest) or any(b.get("fixture_sha256")!=digest for b in branches):
        raise ValueError("Fixture revisions differ")
    scores = []
    for i,b in enumerate(branches):
        samples = list(b["results"].values())
        for row in samples:
            if (not isinstance(row,dict) or type(row.get("passed")) is not bool or
                    type(row.get("ms")) not in (float,int) or not 0<=row["ms"]<=86_400_000):
                raise ValueError("Each result needs a boolean passed and finite ms")
        scores.append(dict(branch="ABC"[i],tests=len(samples),passed=sum(v["passed"] for v in samples),
                           p95_ms=sorted(v["ms"] for v in samples)[math.ceil(.95*len(samples))-1]))
    return sorted(scores,key=lambda r:(-r["passed"],r["p95_ms"]))


def replay(rows):
    # Reject raw event bodies, identities and arbitrary log messages.
    if not isinstance(rows,list) or not rows or len(rows)>5000:
        raise ValueError("Select a redacted event array")
    events = {"sign_in_failed","sign_in_ok","service_restart","timeout","configuration_changed","recovery_ok"}
    for row in rows:
        if (not isinstance(row,dict) or set(row)!={"second","event"} or type(row["second"]) is not int
                or row["second"]<0 or row["event"] not in events):
            raise ValueError("Only relative seconds and known event codes are accepted")
    ordered = sorted(rows,key=lambda row:row["second"])
    counts = Counter(row["event"] for row in ordered)
    possibilities = []
    checks = []
    if counts["sign_in_failed"]:
        possibilities += ["Expired credentials or an outdated client", "Unrecognized sign-in attempts"]
        checks += ["Check approved sign-in history and recent client changes. Counts alone do not identify an actor."]
    if counts["timeout"] or counts["service_restart"]:
        possibilities += ["Deployment interruption", "Dependency outage"]
        checks += ["Compare deployment timestamps and dependency health with the event window."]
    if not counts["configuration_changed"]:
        checks.append("Change history is missing. Review it before attributing a cause.")
    if ordered[-1]["event"]!="recovery_ok":
        checks.append("Recovery unconfirmed. Recheck service health and the expected user flow.")
    return dict(timeline=ordered,counts=dict(counts),possible_causes=possibilities,checks=checks,
                conclusion="Insufficient evidence for attribution")


def find_pages(paths, question):
    from pypdf import PdfReader
    import io
    def terms(text):
        return set(re.findall(r"\w{3,}",text.casefold()))-{"the","and","for","does","what","how","which","this","with","from"}
    query = terms(question)
    if not query or not 1<=len(paths)<=5:
        raise ValueError("Give keywords and one to five PDFs")
    results = []
    for path in paths:
        pdf = PdfReader(io.BytesIO(read_data(path,20_000_000)))
        if pdf.is_encrypted or len(pdf.pages)>200:
            raise ValueError("Select an unlocked PDF of at most 200 pages")
        matches = []
        for number,page in enumerate(pdf.pages,1):
            for line in (page.extract_text() or "").splitlines():
                relevance = len(terms(line)&query)
                if relevance:
                    matches.append((relevance,number,line[:350]))
        results.append(dict(document=path.name,passages=[
            dict(page=n,link=path.resolve().as_uri()+f"#page={n}",excerpt=text)
            for _,n,text in sorted(matches,key=lambda item:-item[0])[:3]],
            status="Keyword evidence" if matches else "No matching text. Check the original page or scan."))
    return results


def main():
    cli = argparse.ArgumentParser()
    modes = cli.add_subparsers(dest="mode",required=True)
    project = modes.add_parser("export")
    project.add_argument("folder",type=Path)
    project.add_argument("--revision",choices=["A","B","C"],default="A")
    project.add_argument("--unverified",action="store_true")
    ask = modes.add_parser("find")
    ask.add_argument("question")
    ask.add_argument("files",type=Path,nargs="+")
    modes.add_parser("compare").add_argument("branches",nargs=3,type=Path)
    modes.add_parser("replay").add_argument("events",type=Path)
    skill = modes.add_parser("manifest")
    for name in ("folder","repository","commit","license","directory"):
        skill.add_argument(name,type=Path if name in ("folder","directory") else str)
    args = cli.parse_args()
    if args.mode=="export":
        from desk_export import export
        print(export(Study("ABC".index(args.revision),int(args.unverified)),args.folder))
        return
    if args.mode=="find":
        result = find_pages(args.files,args.question)
    elif args.mode=="compare":
        result = compare([json.loads(read_data(p)) for p in args.branches])
    elif args.mode=="replay":
        result = replay(json.loads(read_data(args.events)))
    else:
        result = manifest(args.folder,args.repository,args.commit,args.license,args.directory)
    print(json.dumps(result,ensure_ascii=False,indent=2))


if __name__=="__main__":
    main()
