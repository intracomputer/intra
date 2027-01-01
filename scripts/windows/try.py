"""try.py <out folder> <url>...: opens the built browser on a Windows desktop of its own, which no screen shows, with a
throwaway profile and root, takes a picture of each window and says what runs. Start it as the person (run-as-person.ps1)."""
import ctypes as C, ctypes.wintypes as W, subprocess, sys, time, os, struct, zlib, json, shutil
out=sys.argv[1]; urls=sys.argv[2:]
os.makedirs(out,exist_ok=True); log=open(os.path.join(out,'try.log'),'w',encoding='utf-8')
def say(*a): print(*a,file=log,flush=True)
u,g,k=C.WinDLL('user32',use_last_error=True),C.WinDLL('gdi32'),C.WinDLL('kernel32',use_last_error=True)
u.CreateDesktopW.restype=W.HANDLE; u.CreateDesktopW.argtypes=[W.LPCWSTR,C.c_void_p,C.c_void_p,W.DWORD,W.DWORD,C.c_void_p]
for f in (u.GetWindowDC,g.CreateCompatibleDC,g.CreateDIBSection,g.SelectObject): f.restype=C.c_void_p
u.GetWindowDC.argtypes=[W.HWND]; g.CreateCompatibleDC.argtypes=[C.c_void_p]; g.SelectObject.argtypes=[C.c_void_p,C.c_void_p]
g.CreateDIBSection.argtypes=[C.c_void_p,C.c_void_p,W.UINT,C.POINTER(C.c_void_p),C.c_void_p,W.DWORD]; u.PrintWindow.argtypes=[W.HWND,C.c_void_p,W.UINT]
u.SetThreadDesktop.argtypes=[W.HANDLE]; name='intra-try-%d'%os.getpid()
desk=u.CreateDesktopW(name,None,None,0,0x10000000,None); say('desktop',bool(desk),C.get_last_error())
u.SetThreadDesktop(desk)
prof=os.path.join(out,'profile'); root=os.path.join(out,'root')
if '--first' not in urls: os.makedirs(os.path.join(root,'agents'),exist_ok=True)  # --first: as on a computer that never had it
urls=[x for x in urls if x!='--first']
# --env=NAME=value: a word of the app's environment for this try.
for x in urls:
    if x.startswith('--env='): word,_,value=x[6:].partition('='); os.environ[word]=value
urls=[x for x in urls if not x.startswith('--env=')]
# INTRA_EXE: another build than the one just made, such as the installed one.
exe=os.path.expandvars(os.environ.get('INTRA_EXE') or r'%LOCALAPPDATA%\IntraTry\app\chrome.exe')

# What is downloaded lands with the try, never in the person's own Downloads.
pr=os.path.join(prof,'Default','Preferences')
if not os.path.exists(pr): os.makedirs(os.path.dirname(pr),exist_ok=True); os.makedirs(os.path.join(out,'got'),exist_ok=True); json.dump({'download':{'default_directory':os.path.join(out,'got'),'prompt_for_download':False},'savefile':{'default_directory':os.path.join(out,'got')}},open(pr,'w'))
class SI(C.Structure): _fields_=[('cb',W.DWORD),('r',W.LPWSTR),('d',W.LPWSTR),('t',W.LPWSTR)]+[(n,W.DWORD) for n in 'x y xs ys xc yc fa fl'.split()]+[('sw',W.WORD),('c2',W.WORD),('r2',C.c_void_p),('i',W.HANDLE),('o',W.HANDLE),('e',W.HANDLE)]
class PI(C.Structure): _fields_=[('p',W.HANDLE),('t',W.HANDLE),('pid',W.DWORD),('tid',W.DWORD)]
# --hub: the hub is started by hand first, so that what it says is kept.
if '--hub' in os.environ.get('INTRA_TRY','')+' '.join(sys.argv):
    urls=[x for x in urls if x!='--hub']; b=os.path.join(os.path.dirname(exe),'intra-bundle')
    subprocess.Popen([b+r'\hub.exe','--root='+root,'--listen=127.0.0.1:0','--seed='+b],cwd=b,stderr=open(os.path.join(out,'hub.txt'),'w'),stdout=subprocess.DEVNULL,creationflags=0x08000000); time.sleep(4)
# --linked: the browser is started from another folder that is hard links and junctions to the real one, which the hub must not take for its own.
if '--linked' in urls:
    urls.remove('--linked'); far=os.path.join(out,'linked'); os.makedirs(far,exist_ok=True); near=os.path.dirname(exe)
    for x in os.listdir(near):
        a,b=os.path.join(near,x),os.path.join(far,x)
        if not os.path.exists(b): os.link(a,b) if os.path.isfile(a) else subprocess.run(['cmd','/c','mklink','/J',b,a],capture_output=True,creationflags=0x08000000)
    exe=os.path.join(far,'chrome.exe')
s=SI(); s.cb=C.sizeof(SI); s.d=name; p=PI()
# --plain: no remote-debugging port, as the person's own app runs: for a site that looks for an automated browser.
plain='--plain' in urls; urls=[x for x in urls if x!='--plain']
cmd=subprocess.list2cmdline([exe,'--user-data-dir='+prof,'--intra-root='+root,'--no-first-run','--no-default-browser-check','--use-mock-keychain','--password-store=basic','--enable-logging','--v=0','--window-size=1280,800',*([] if plain else ['--remote-debugging-port=0']),
    # A window on a desktop nobody sees counts as covered, and a covered page is not drawn.
    '--disable-features=CalculateNativeWinOcclusion','--disable-backgrounding-occluded-windows',*[x for x in urls if not x.startswith('--do=')]])
say(cmd); ok=k.CreateProcessW(None,C.create_unicode_buffer(cmd),None,None,False,0,None,os.path.dirname(exe),C.byref(s),C.byref(p)); say('started',ok,C.get_last_error(),p.pid)
def png(path,w,h,bits):
    rows=b''.join(b'\0'+bytes(c for x in range(w) for c in (bits[(y*w+x)*4+2],bits[(y*w+x)*4+1],bits[(y*w+x)*4])) for y in range(h))
    ch=lambda t,d: struct.pack('>I',len(d))+t+d+struct.pack('>I',zlib.crc32(t+d))
    open(path,'wb').write(b'\x89PNG\r\n\x1a\n'+ch(b'IHDR',struct.pack('>IIBBBBB',w,h,8,2,0,0,0))+ch(b'IDAT',zlib.compress(rows))+ch(b'IEND',b''))
steps=[x[5:] for x in urls if x.startswith('--do=')]
time.sleep(int(os.environ.get('INTRA_WAIT','12'))); n=0
CB=C.WINFUNCTYPE(C.c_bool,W.HWND,W.LPARAM)
def each(h,_):
    global n
    r=W.RECT(); u.GetWindowRect(h,C.byref(r)); w,hh=r.right-r.left,r.bottom-r.top; t=C.create_unicode_buffer(300); u.GetWindowTextW(h,t,300); c=C.create_unicode_buffer(99); u.GetClassNameW(h,c,99)
    if not u.IsWindowVisible(h) or w<50 or hh<50: return True
    say('window',c.value,repr(t.value),w,hh)
    dc=u.GetWindowDC(h); m=g.CreateCompatibleDC(dc); bi=struct.pack('<IiiHHIIiiII',40,w,-hh,1,32,0,0,0,0,0,0); b=C.c_void_p(); bm=g.CreateDIBSection(dc,bi,0,C.byref(b),None,0); g.SelectObject(m,bm); say('print',u.PrintWindow(h,m,2)); png(os.path.join(out,'window-%d.png'%n),w,hh,C.string_at(b,w*hh*4)); n+=1; return True
u.EnumDesktopWindows.argtypes=[W.HANDLE,CB,W.LPARAM]; u.EnumDesktopWindows(desk,CB(each),0)
# --do=<step>+<step>…: hit:x,y  press:x,y  over:x,y  key:<virtual key>  type:<words, _ for a space>  wait:<s>  shot. In the visible window's own points.
M=u.PostMessageW; M.argtypes=[W.HWND,W.UINT,W.WPARAM,W.LPARAM]; Q=u.SendMessageW; Q.argtypes=M.argtypes; Q.restype=C.c_ssize_t
def main():
    got=[]
    def f(h,_):
        c=C.create_unicode_buffer(99); u.GetClassNameW(h,c,99); t=C.create_unicode_buffer(300); u.GetWindowTextW(h,t,300)
        if c.value=='Chrome_WidgetWin_1' and t.value and u.IsWindowVisible(h): got.append((h,t.value))
        return True
    u.EnumDesktopWindows(desk,CB(f),0); return got
# dialog:<verb> acts in Windows' own dialog, which is a window of its own: shot, type=<paths, each in quotes when there are
# several>, ok, cancel.
def dialog(step):
    verb,_,words=step.partition('=')
    found=[]
    def kind(h):
        c=C.create_unicode_buffer(99); u.GetClassNameW(h,c,99); return c.value
    def top(h,_):
        if kind(h)=='#32770' and u.IsWindowVisible(h): found.append(h)
        return True
    u.EnumDesktopWindows(desk,CB(top),0)
    if not found: say('dialog',step,'none open'); return
    d=found[0]; boxes=[]
    def child(h,_):
        if kind(h)=='Edit' and u.IsWindowVisible(h): boxes.append(h)
        return True
    u.EnumChildWindows.argtypes=[W.HWND,CB,W.LPARAM]; u.EnumChildWindows(d,CB(child),0)
    if verb=='shot': each(d,0)
    elif verb=='type' and boxes: text=C.create_unicode_buffer(words); Q(boxes[-1],0x0C,0,C.addressof(text))
    elif verb in('ok','cancel'): M(d,0x111,1 if verb=='ok' else 2,0)
    time.sleep(.6); say('dialog',step,'boxes',[u.GetDlgCtrlID(h) for h in boxes],'open',bool(u.IsWindow(d)))
for step in '+'.join(steps).split('+') if steps else []:
    did,_,to=step.partition(':')
    if did=='dialog': dialog(to); continue
    all=main()
    if not all: say('step',step,'no window'); continue
    h=all[0][0]
    if did in('hit','press','over','drag'):
        x,y=[int(i) for i in to.split(',')[:2]]; q=W.POINT(x,y); u.ClientToScreen(h,C.byref(q)); at=(q.y&0xffff)<<16|(q.x&0xffff); here=(y&0xffff)<<16|x; ht=Q(h,0x84,0,at); say('step',step,'hit',ht)
        if did!='hit':
            nc=ht not in(1,0); M(h,0xA0 if nc else 0x200,ht if nc else 0,at if nc else here); time.sleep(.4)
            if did=='press' and nc: M(h,0xA1,ht,at); time.sleep(.1); M(h,0xA2,ht,at)
            elif did=='press': M(h,0x201,1,here); time.sleep(.1); M(h,0x202,0,here)
    elif did=='key': v=int(to,0); sc=u.MapVirtualKeyW(v,0)<<16|1; M(h,0x100,v,sc); M(h,0x101,v,sc|0xC0000000)
    elif did=='type':
        for c in to.replace('_',' '): v=u.VkKeyScanW(ord(c))&255; sc=u.MapVirtualKeyW(v,0)<<16|1; M(h,0x100,v,sc); M(h,0x101,v,sc|0xC0000000); time.sleep(.05)
    elif did=='wait': time.sleep(float(to))
    elif did=='shot': each(h,0)
    time.sleep(.6); r=W.RECT(); u.GetWindowRect(h,C.byref(r)); say('after',step,'there',bool(u.IsWindow(h)),'large',bool(u.IsZoomed(h)),'small',bool(u.IsIconic(h)),(r.left,r.top,r.right,r.bottom),[t for _,t in main()])
code=W.DWORD(); k.GetExitCodeProcess(p.p,C.byref(code)); say('exit code (259 = runs)',code.value)
pf=os.path.join(prof,'DevToolsActivePort')
if os.path.exists(pf):
    import urllib.request; port=open(pf).read().split()[0]
    for q in ('version','list'): say(q,urllib.request.urlopen('http://127.0.0.1:%s/json/%s'%(port,q),timeout=5).read().decode()[:3000])
r=subprocess.run(['powershell','-NoProfile','-c',"Get-CimInstance Win32_Process -Filter \"Name='chrome.exe'\" | ?{$_.CommandLine -like '*%s*' -or $_.ParentProcessId -eq %d} | %%{ \"$($_.ProcessId) $([int]($_.WorkingSetSize/1MB)) MB $([regex]::Match($_.CommandLine,'--type=\\S+|--utility-sub-type=\\S+').Value)\" }"%(os.path.basename(out),p.pid)],capture_output=True,text=True,creationflags=0x08000000); say(r.stdout,r.stderr[-500:])
r=subprocess.run(['powershell','-NoProfile','-c',"Get-CimInstance Win32_Process | ?{$_.ExecutablePath -like '*intra-bundle*'} | %{ \"$($_.ProcessId) of $($_.ParentProcessId) $($_.CreationDate.ToString('HH:mm:ss')) $($_.CommandLine)\" }"],capture_output=True,text=True,creationflags=0x08000000); say('OURS',time.strftime('%H:%M:%S')); say(r.stdout)
hf=os.path.join(root,'hub')
if os.path.exists(hf):
    t=open(hf).read(); say('hub file',len(t),t.split()[0][:60] if t.split() else '')
if '--stay' not in os.environ.get('INTRA_TRY',''): subprocess.run(['taskkill','/pid',str(p.pid),'/t','/f'],capture_output=True,creationflags=0x08000000)
# The hub outlives the browser: this root's own is ended by its number.
hub=os.path.join(root,'hub.launched')
if os.path.exists(hub) and '--stay' not in os.environ.get('INTRA_TRY',''):
    pid=open(hub).read().strip(); r=subprocess.run(['tasklist','/fi','PID eq '+pid,'/fo','csv','/nh'],capture_output=True,text=True,creationflags=0x08000000); say('hub',pid,r.stdout.strip())
    if 'hub.exe' in r.stdout: subprocess.run(['taskkill','/pid',pid,'/t','/f'],capture_output=True,creationflags=0x08000000)
for d,_,fs in os.walk(root): say('root',d[len(root):] or '.',len(fs),fs[:8])
hl=os.path.join(root,'hub.log')
if os.path.exists(hl): say(open(hl,errors='replace').read()[-2500:])
ht=os.path.join(out,'hub.txt')
if os.path.exists(ht):
    say('HUB SAYS'); say(open(ht,errors='replace').read()[-5000:]); subprocess.run(['powershell','-NoProfile','-c',"Get-CimInstance Win32_Process -Filter \"Name='hub.exe'\" | ?{$_.CommandLine -like '*%s*'} | %%{ taskkill /pid $_.ProcessId /t /f }"%root.replace(chr(92),chr(92))],capture_output=True,creationflags=0x08000000)
dbg=os.path.join(prof,'chrome_debug.log')
if os.path.exists(dbg): say(open(dbg,errors='replace').read()[-6000:])
say('END')
