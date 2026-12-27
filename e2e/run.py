"""Uses the whole app in a real Chrome, with agents working through st at the same time.

    just e2e                      # uses the Chrome you already have; pictures go to e2e/out

It uses its own temporary data and port 4850, never your real tasks.
"""
import json, os, subprocess, sys, tempfile, time
from pathlib import Path
from playwright.sync_api import sync_playwright,expect
H=tempfile.mkdtemp(prefix="stdata");E={**os.environ,"SIDETRACK_HOME":H};E.pop("SIDETRACK_KEY",None);ROOT=Path(__file__).resolve().parent.parent;B=str(ROOT/"bin"/("sidetrack.exe" if os.name=="nt" else "sidetrack"));(ROOT/"e2e/out").mkdir(exist_ok=True);S=str(ROOT/"e2e/out")+"/"
def st(*a,key=None):
    r=subprocess.run([B,*a],env={**E,**({"SIDETRACK_KEY":key} if key else {})},capture_output=True,encoding="utf-8");return r.stdout+r.stderr
n=[0,0]
def ck(name,c,x=""):
    n[0 if c else 1]+=1
    if not c:print("FAIL",name,str(x)[:300])
repo=tempfile.mkdtemp(prefix="my-app");subprocess.run(["git","init","-q","-b","main",repo]);subprocess.run(["git","-C",repo,"-c","user.name=Ann","-c","user.email=ann@example.com","-c","commit.gpgsign=false","commit","-q","--allow-empty","-m","Start the app"]);(Path(repo)/"new.txt").touch()
srv=subprocess.Popen([B,"serve","--port","4850"],env=E,stdout=subprocess.DEVNULL);time.sleep(1)
try:
  with sync_playwright() as p:
    br=p.chromium.launch(executable_path=os.environ.get("CHROME"),channel=None if os.environ.get("CHROME") else "chrome",args=["--no-sandbox"] if hasattr(os,"getuid") and os.getuid()==0 else []);cx=br.new_context(viewport={"width":1440,"height":900},color_scheme="dark");g=cx.new_page();g.set_default_timeout(5000)
    er=[];g.on("pageerror",lambda e:er.append(str(e)));g.on("console",lambda m:m.type=="error" and er.append(m.text))
    U="http://localhost:4850/";go=lambda h:(g.goto(U+"#"+h),g.wait_for_timeout(250));btn=lambda t,**k:g.get_by_role("button",name=t,exact=True,**k)
    dlg=g.get_by_role("dialog");shot=lambda f:g.screenshot(path=S+f+".png");text=lambda:g.inner_text("main")
    def tasks():return json.loads(st("task","list","--json"))
    go("/now");ck("first run","Nothing needs you" in text() and "Type your first task" in text())
    # projects and agents
    btn("Add a project").click();dlg.get_by_label("Name").fill("my-app");dlg.get_by_label("Folder").fill(str(Path(H)/"nope"));btn("Create project").click();expect(dlg.get_by_role("alert")).to_contain_text("isn't a git repo")
    dlg.get_by_label("Folder").fill(str(Path(repo).parent));btn("Browse").click();expect(dlg.get_by_role("group",name="Choose a git repo").get_by_role("listitem").first).to_be_visible();shot("folders");dlg.get_by_role("group",name="Choose a git repo").get_by_role("button",name=Path(repo).name).click();ck("chosen folder",dlg.get_by_label("Folder").input_value()==repo,dlg.get_by_label("Folder").input_value())
    btn("Create project").click();expect(g.get_by_role("heading",name="my-app",level=1)).to_be_visible();ck("repo path",repo in text());expect(g.get_by_text("1 uncommitted file")).to_be_visible();ck("branch","main" in text());g.get_by_text("Recent commits").click();expect(g.get_by_text("Start the app")).to_be_visible();shot("repo")
    keys={}
    for a in("Codex","Claude Code"):
        btn("Add an agent").click();dlg.get_by_label("Name").fill(a);btn("Add agent").click();keys[a]=dlg.locator("pre").first.inner_text().split("=")[1].strip();btn("Done").click()
    cod,cla=keys["Codex"],keys["Claude Code"]
    # quick add
    go("/now");q=g.get_by_label("Add a task")
    def quick(t):q.fill(t);q.press("Enter");expect(q).to_have_value("")
    q.fill("Call the dentist today #life");expect(g.locator("#quick-hint")).to_contain_text("due today, in Life");q.press("Enter");expect(q).to_have_value("")
    quick("Water the plants today every week");quick("Mistake");g.get_by_role("status").get_by_role("button",name="Undo").click();g.wait_for_timeout(200);ck("undo add",len(tasks())==2)
    # sprint and labels
    go("/plan");btn("New sprint").click();g.get_by_label("Name").fill("Sprint 5");btn("Create sprint").click();expect(g.get_by_text("days left")).to_be_visible()
    btn("New sprint").click();ck("suggests",g.get_by_label("Name").input_value()=="Sprint 6");btn("Create sprint").click()
    for l in("auth","design"):g.get_by_label("New label").fill(l);btn("Add").click();expect(g.get_by_label("New label")).to_have_value("")
    g.get_by_label("New label").fill("Auth");btn("Add").click();expect(g.get_by_text("already have a label")).to_be_visible()
    # full form
    go("/board?project=my-app");g.keyboard.press("c");expect(dlg).to_be_visible();ck("c uses the project",dlg.get_by_label("Project").evaluate("e=>e.selectedOptions[0].text")=="my-app");btn("Cancel").click()
    btn("New task").click();btn("Create task").click();expect(dlg.get_by_role("alert").last).to_contain_text("title")
    ck("defaults to project & sprint",dlg.get_by_label("Project").evaluate("e=>e.selectedOptions[0].text")=="my-app")
    btn("Issue").click();dlg.get_by_label("Title").fill("Fix <b>login</b> timeout");dlg.get_by_label("Project").select_option(label="my-app");dlg.get_by_label("Priority").select_option("high");dlg.get_by_label("Sprint").select_option(label="Sprint 5");btn("auth").click();dlg.get_by_label("New label").fill("slow");dlg.get_by_label("New label").press("Enter");expect(btn("slow")).to_have_attribute("aria-pressed","true");btn("Codex").click();btn("Create issue").click();expect(dlg).to_have_count(0)
    t=[x for x in tasks() if "login" in x["title"]][0];I=str(t["id"]);ck("saved form",t["kind"]=="issue" and t["assignee"]=="Codex" and len(t["labels"])==2 and t["sprint_id"]>0,t);ck("no html","Fix <b>login</b> timeout" in text())
    # agent works while the page is open
    st("task","start",I,key=cod);st("task","comment",I,"Moved the limit to the config file",key=cod);st("task","ask",I,"Is 30 seconds the right default?",key=cod);st("task","review",I,"Added two tests",key=cod)
    go("/now");expect(g.get_by_role("heading",level=1)).to_have_text("1 thing needs you",timeout=5000);ck("question shown","Is 30 seconds" in text())
    for a in(("Move settings to the new layout",),("Upgrade database driver",)):st("task","add",a[0],"--project","my-app","--sprint","Sprint 5")
    m=str([x for x in tasks() if "settings" in x["title"]][0]["id"]);st("task","start",m,key=cla);st("task","comment",m,"First half moved",key=cla)
    expect(g.get_by_text("Working without you")).to_be_visible(timeout=5000);g.wait_for_timeout(300);shot("now")
    btn2=g.get_by_role("link",name="Answer").click();expect(g.get_by_text("Question for you")).to_be_visible();shot("task")
    c=g.get_by_label("Add a comment");c.fill("Yes, 30 seconds is fine.");btn("Comment").click();expect(g.get_by_text("You answered")).to_be_visible();ck("now review","Needs your review" in text())
    g.locator(".log").get_by_role("button",name="Edit").click();g.get_by_label("Edit comment").fill("Yes, 30 is fine.");btn("Save").click();expect(g.get_by_text("edited")).to_be_visible()
    c.fill("Use <= 0");btn("Send back to Codex").click();g.wait_for_timeout(300);ck("sent back",json.loads(st("task","show",I,"--json"))["task"]["status"]=="doing" and "Use <= 0" in st("task","show",I))
    st("task","review",I,key=cod);expect(btn("Mark as done")).to_be_visible();g.wait_for_timeout(2300);btn("Mark as done").click();expect(g.get_by_text("Finished: Fix")).to_be_visible();g.get_by_role("status").get_by_role("button",name="Undo").click();g.wait_for_timeout(300);ck("undo done",json.loads(st("task","show",I,"--json"))["task"]["status"]=="review")
    btn("Edit details").click();dlg.get_by_label("Status").select_option("done");btn("Save changes").click();expect(btn("Reopen")).to_be_visible()
    # repeating task
    go("/now");g.get_by_label("Finish Water the plants").click();expect(g.get_by_text("The next one is")).to_be_visible();g.get_by_role("status").get_by_role("button",name="Undo").click();g.wait_for_timeout(300);ck("undo repeat",len([x for x in json.loads(st("export"))["tasks"] if "plants" in x["title"]])==1)
    # board: drag, filters, list
    go("/board");col=lambda s:g.get_by_role("region",name=s,exact=True)
    src=g.locator(".card",has_text="Call the dentist");d=col("Doing");bb=d.bounding_box();src.drag_to(d,target_position={"x":60,"y":bb["height"]-15});g.wait_for_timeout(300);ck("drag to end",d.locator(".title").all_inner_texts()[-1]=="Call the dentist",d.locator(".title").all_inner_texts())
    a=d.locator(".card").last;a.drag_to(d.locator(".card").first,target_position={"x":40,"y":3});g.wait_for_timeout(300);ck("drag to top",d.locator(".title").first.inner_text()=="Call the dentist")
    d.locator(".card").first.drag_to(col("To do"),target_position={"x":60,"y":300});g.wait_for_timeout(300);shot("board")
    g.get_by_label("Type",exact=True).select_option("issue");g.wait_for_timeout(200);ck("issue filter",g.locator(".card").count()==1);g.get_by_label("Type",exact=True).select_option("")
    g.get_by_label("Sprint",exact=True).select_option(label="Sprint 5");expect(g.get_by_text("1 of 3 done")).to_be_visible();btn("List").click();g.wait_for_timeout(200);ck("list",g.locator("tbody tr").count()==3);shot("list")
    g.get_by_label("Sprint for Upgrade database driver").select_option("0");expect(g.get_by_text("1 of 2 done")).to_be_visible()
    btn("Finish sprint").click();expect(dlg).to_contain_text("1 task done, 1 not done");shot("finish");dlg.get_by_role("button",name="Finish sprint").click();expect(g.locator(".strip")).to_contain_text("Sprint 6")
    go("/plan");g.wait_for_timeout(200);shot("plan");btn("Delete slow").click();expect(g.get_by_text("The tasks stay")).to_be_visible();btn("Delete label").click();expect(btn("Delete slow")).to_have_count(0)
    go("/board?project=my-app");btn("Edit project").click();btn("Delete").click();expect(dlg.get_by_role("alert")).to_contain_text("still has 3 tasks");btn("Cancel").click()
    go(f"/task/{m}");btn("Edit details").click();dlg.get_by_label("Waits for").select_option(label="Upgrade database driver");shot("form");btn("Save changes").click();expect(g.get_by_text("Waits for Upgrade")).to_be_visible()
    btn("Edit details").click();btn("Delete").click();btn("Delete task").click();g.wait_for_timeout(300);ck("deleted","no task" in st("task","show",m))
    with g.expect_download() as dl:btn("Export everything").click()
    ck("export",json.load(open(dl.value.path()))["app"]=="sidetrack")
    rp=st("report","--from","2020-01-01");ck("report","Added two tests" in rp and "Done by: Codex" in rp,rp)
    for w in(1440,400):
        g.set_viewport_size({"width":w,"height":800})
        for h in("/now","/board","/board?view=list","/plan",f"/task/{I}"):go(h);ck(f"no overflow {w} {h}",g.evaluate("document.documentElement.scrollWidth")<=w)
    shot("phone");g.set_viewport_size({"width":1440,"height":900});g.emulate_media(color_scheme="light");go(f"/task/{I}");shot("task-light");go("/now");g.wait_for_timeout(200);shot("now-light")
    er0=list(er)
    srv.terminate();srv.wait();expect(g.get_by_text("isn't running")).to_be_visible(timeout=6000)
    srv=subprocess.Popen([B,"serve","--port","4850"],env=E,stdout=subprocess.DEVNULL);expect(g.get_by_text("isn't running")).to_have_count(0,timeout=8000)
    print("browser errors:",[e for e in er0 if "400" not in e][:4]);print("passed",n[0],"failed",n[1])
finally:srv.terminate()
sys.exit(1 if n[1] else 0)
