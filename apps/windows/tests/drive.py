# Opens the Windows app, clicks through it and takes a picture of each step.
#   python drive.py <WrenTV.exe> <pictures folder> <part: pages | player | styles | live | rest | update>
import ctypes, os, re, subprocess, sys, time, traceback
ctypes.windll.shcore.SetProcessDpiAwareness(2)
from PIL import ImageGrab
from pywinauto import Application, keyboard
class mouse:
    '''The mouse as Windows itself would hear it: WinUI doesn't notice a cursor that's only been put somewhere.'''
    user = ctypes.windll.user32
    at = (0, 0)
    @classmethod
    def move(c, coords):
        x, y = coords; c.at = coords
        c.user.mouse_event(0x8001, int(x * 65535 / (c.user.GetSystemMetrics(0) - 1)), int(y * 65535 / (c.user.GetSystemMetrics(1) - 1)), 0, 0)
    @classmethod
    def click(c, button='left', coords=None):
        if coords: c.move(coords)
        time.sleep(.06); down, up = (2, 4) if button == 'left' else (8, 16)
        c.user.mouse_event(down, 0, 0, 0, 0); time.sleep(.05); c.user.mouse_event(up, 0, 0, 0, 0)
    @classmethod
    def scroll(c, coords, wheel_dist):
        c.move(coords)
        for _ in range(abs(wheel_dist)): c.user.mouse_event(0x800, 0, 0, 120 if wheel_dist > 0 else -120 & 0xffffffff, 0); time.sleep(.02)
EXE, OUT, PART = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2]), sys.argv[3]
os.makedirs(OUT, exist_ok=True)
count, failed = 0, []
proc = subprocess.Popen([EXE])
app = Application(backend='uia').connect(process=proc.pid, timeout=60)
win = app.top_window(); win.wait('visible', 60)
win.set_focus()
ctypes.windll.user32.ShowWindow(win.handle, 3); time.sleep(1)

def shot(name, wait=0.0):
    global count
    time.sleep(wait); count += 1
    ImageGrab.grab().save(os.path.join(OUT, f'{PART}-{count:02}-{name}.png'))
    if proc.poll() is not None: raise SystemExit(f'the app quit ({proc.returncode}) at {name}')

def seen(kinds=('Button', 'ListItem', 'Edit')):
    r = []
    for k in kinds:
        for e in win.descendants(control_type=k):
            try:
                b = e.rectangle()
                if b.width() > 2 and b.height() > 2: r.append((e.element_info.name, b))
            except Exception: pass
    return r

def find(name, nth=0, tries=20):
    for _ in range(tries):
        all_ = seen()
        hit = [b for n, b in all_ if n == name] or [b for n, b in all_ if n.startswith(name)] or [b for n, b in all_ if name.lower() in n.lower()]
        w = win.rectangle(); hit = [b for b in hit if w.top <= b.mid_point().y < w.bottom and w.left <= b.mid_point().x < w.right]
        if len(hit) > nth: return hit[nth].mid_point()
        time.sleep(.4)
    print('  on show:', sorted({n for n, _ in seen() if n})[:70])
    raise LookupError(name)

def click(name, nth=0, button='left', double=False):
    p = find(name, nth)
    mouse.move((p.x - 3, p.y - 3)); time.sleep(.1)
    mouse.click(button=button, coords=(p.x, p.y))
class Cursor(ctypes.Structure): _fields_ = [('size', ctypes.c_uint), ('flags', ctypes.c_uint), ('h', ctypes.c_void_p), ('x', ctypes.c_long), ('y', ctypes.c_long)]
def pointer(when):
    c = Cursor(); c.size = ctypes.sizeof(c); ctypes.windll.user32.GetCursorInfo(ctypes.byref(c)); print(f'pointer {when}: flags {c.flags} shape {c.h} at {c.x},{c.y}')
def key(k, wait=.3): keyboard.send_keys(k); time.sleep(wait)
def wake():
    r = win.rectangle(); p = r.mid_point(); x, y = p.x, p.y; pointer('before')
    for i in range(6): mouse.move((x + i * 6, y - 60 + i * 4)); time.sleep(.04)
    time.sleep(.3); pointer('after')
def wheel(n):
    r = win.rectangle(); mouse.scroll(coords=(r.mid_point().x, r.top + r.height() * 3 // 4), wheel_dist=n); time.sleep(.8)
def step(name, f, wait=1.5):
    t = time.time()
    try: f(); shot(name, wait)
    except SystemExit: raise
    except Exception as e:
        failed.append(f'{name}: {e!r}'); print('FAILED', name, repr(e)); shot('FAILED-' + name)
    print(f'{name} {time.time() - t:.1f}s', flush=True)

def size(w, h): win.restore(); time.sleep(.5); ctypes.windll.user32.MoveWindow(win.handle, 0, 0, w, h, True); time.sleep(1.5)
def in_view(name):
    '''The title page's buttons are on show without scrolling, whatever shape the window is.'''
    w = win.rectangle(); b = next((b for n, b in seen(('Button',)) if n.startswith(name)), None)
    print(f'{name}: {b} in {w}')
    if b is None or b.bottom > w.bottom - 10: raise AssertionError(f'{name} is off the screen: {b} in {w}')

def edges(when):
    '''Full screen leaves nothing of its own around the picture.'''
    im = ImageGrab.grab().convert('RGB'); w, h = im.size
    at = {'left': [im.getpixel((x, h // 3)) for x in range(3)], 'right': [im.getpixel((w - 1 - x, h // 3)) for x in range(3)], 'top': [im.getpixel((w // 3, y)) for y in range(3)], 'bottom': [im.getpixel((w // 3, h - 1 - y)) for y in range(3)]}
    import win32gui
    print(f'{when}: window {win32gui.GetWindowRect(win.handle)} client {win32gui.GetClientRect(win.handle)} from {win32gui.ClientToScreen(win.handle, (0, 0))} style {win32gui.GetWindowLong(win.handle, -16) & 0xffffffff:08x}', at)
    dark = [k for k, v in at.items() if sum(v[0]) < 30 and sum(v[2]) > 60]
    if dark: raise AssertionError(f'a black line at the {dark}')
def film():
    '''From the full list: the rows are in no fixed order and it may be past the end of one.'''
    click('All of Movies'); time.sleep(3); click('Harbor Lights'); time.sleep(3)
def styles():
    '''Changes everything on the subtitle style page, with a picture straight after each and one a little later.'''
    click('Movies'); time.sleep(3); film(); click('Play'); time.sleep(7)
    step('list', lambda: (wake(), click('Subtitles')), .3)
    step('style', lambda: click('Subtitle style'), 0); shot('style-later', 1)
    for n in ('Extra large', 'Bold', 'Yellow', 'Shadow', 'Screen edge', 'None', 'Picture', 'Tiny', 'Outline', 'Reset'):
        step(n.lower().replace(' ', '-'), lambda n=n: click(n), 0); shot(n.lower().replace(' ', '-') + '-later', .7)
    step('back', lambda: click('Subtitle style'), 0); shot('back-later', .7)
    key('{ESC}')
    step('full', lambda: (key('f'), time.sleep(4.5), edges('full')), 0)
    key('f'); time.sleep(1.5); size(1900, 780)
    step('wide', lambda: time.sleep(4.5), 0)
    step('wide-fill', lambda: (key('z'), time.sleep(4.5)), 0)
    step('wide-fill-controls', lambda: wake(), .4)
    step('wide-whole', lambda: click('Show the whole picture'), .6); shot('wide-whole-later', 5)
    step('full-again', lambda: (key('f'), time.sleep(4.5), key('z'), time.sleep(2), edges('full again')), 0)
    step('full-controls', lambda: wake(), .5)
    step('not-full', lambda: key('f'), 2)

def pages():
    step('home', lambda: None)
    step('home-down', lambda: wheel(-6)); step('home-end', lambda: wheel(-20))
    step('movies', lambda: click('Movies'), 3)
    def narrow():
        click('All of Movies'); time.sleep(3); click('Filter'); time.sleep(.5)
        for some in ('pa', 'per'): keyboard.send_keys(some); time.sleep(1.2)
        if len(cards()) != 1: raise AssertionError(f'filtered: {cards()}')
    step('movies-filter', narrow)
    def all_again():
        keyboard.send_keys('{BACKSPACE 5}'); time.sleep(1.5)
        if len(cards()) < 14: raise AssertionError(f'not all back: {cards()}')
    step('movies-all', all_again)
    step('movies-back', lambda: (key('{ESC}'), find('All of Movies')), 1)
    step('film', lambda: (film(), in_view('Play')))
    for w, h in ((1920, 700), (1400, 880), (1100, 680)): step(f'film-{w}x{h}', lambda: (size(w, h), in_view('Play')))
    ctypes.windll.user32.ShowWindow(win.handle, 3); time.sleep(1)
    step('film-down', lambda: wheel(-10))
    step('back', lambda: key('{ESC}'), 3)
    step('shows', lambda: click('TV Shows'), 3)
    step('show', lambda: (click('Night Ferry'), time.sleep(3), in_view('Play')))
    step('show-down', lambda: wheel(-5))
    step('account', lambda: (wheel(20), click('Account')))
    step('settings', lambda: click('Settings'), 3)
    step('settings-down', lambda: wheel(-10))
    step('search', lambda: (wheel(30), click('Search'), time.sleep(.3), keyboard.send_keys('paper')), 3)

def words(): return [e.element_info.name for e in win.descendants(control_type='Text')]
def says(t):
    for _ in range(15):
        if any(t == w for w in words()): return
        time.sleep(.3)
    raise AssertionError(f'{t!r} is not on show: {words()[:25]}')
def cards(): return [n for n, b in seen(('ListItem',))]
def watchlist():
    '''The grid that a long row leads to. 14 movies, one of them watched, 6 under 90 minutes.'''
    step('watchlist-all', lambda: (click('All Movies'), time.sleep(3), says('13 movies')))
    step('watchlist-watched', lambda: (click('Hide watched'), says('14 movies')))
    step('watchlist-length-menu', lambda: click('Any length'), .6)
    step('watchlist-length', lambda: (click('Under 90 min'), says('6 of 14 movies')))
    step('watchlist-any', lambda: (click('Under 90 min'), time.sleep(.6), click('Any length'), says('14 movies')))
    step('watchlist-genres', lambda: click('All genres'), .6)
    def title():
        key('{ESC}'); click('Newest added'); time.sleep(.6); click('Title'); time.sleep(1.5)
        got = [n.split(',')[0] for n in cards()]; bare = lambda n: re.sub('^(the|a|an) ', '', n.lower())
        print('in order:', got)
        if len(got) < 5 or got != sorted(got, key=bare): raise AssertionError(f'not in order: {got}')
    step('watchlist-title', title)
    step('watchlist-find', lambda: (click('Filter'), time.sleep(.5), keyboard.send_keys('moons'), says('1 of 14 movies')))
    step('watchlist-none', lambda: (keyboard.send_keys('zz'), says('Nothing matches')))
    step('watchlist-find-again', lambda: (keyboard.send_keys('{BACKSPACE 7}'), says('14 movies')))
    step('watchlist-pick', lambda: (click('Pick for me'), time.sleep(3), in_view('Play')))
    step('watchlist-back', lambda: (key('{ESC}'), says('14 movies')), 1)
    step('watchlist-page', lambda: (key('{ESC}'), time.sleep(2), find('All Movies')), 1)

def rest():
    for n in ('Calendar', 'Collections', 'Watchlist'): step(n.lower(), lambda n=n: click(n), 3)
    watchlist()
    step('downloads', lambda: (click('Account'), time.sleep(.6), click('Downloads')), 2)
    step('menu', lambda: (click('Home'), time.sleep(3), click('Copperline', button='right')))
    step('small', lambda: (key('{ESC}'), win.restore(), time.sleep(.5), ctypes.windll.user32.MoveWindow(win.handle, 0, 0, 900, 640, True)), 2)
    step('people', lambda: (click('Account'), time.sleep(.6), click('Sam')), 4)
    step('kids', lambda: (click('Account'), time.sleep(.6), click('Milo')), 4)

def player():
    click('Movies'); time.sleep(3); film()
    step('starting', lambda: click('Play'), .6)
    step('playing', lambda: None, 6)
    step('skip-intro', lambda: (wake(), key('{RIGHT}')), 2)
    for n in ('Chapters', 'Audio', 'Version', 'Subtitles'):
        step(n.lower(), lambda n=n: (wake(), click(n)))
        if n != 'Subtitles': key('{ESC}')
    step('subs-on', lambda: click('English'), 3)
    step('style', lambda: (wake(), click('Subtitles'), time.sleep(.5), click('Subtitle style')))
    step('timing', lambda: (click('Subtitle style'), time.sleep(.4), click('Subtitle timing')))
    step('stats', lambda: (key('{ESC}'), key('i')), 2)
    step('hidden', lambda: (key('i'), time.sleep(4.5), pointer('hidden')), .3)
    step('timeline', lambda: (wake(), hover_line(.5)))
    step('sought', lambda: (wake(), mouse.click(coords=line(.5))), 3)
    step('click-pause', lambda: mouse.click(coords=(900, 400)), 1)
    step('click-play', lambda: mouse.click(coords=(900, 400)), 1)
    step('full', lambda: key('f'), 3)
    step('version-720', lambda: (wake(), click('Version'), time.sleep(.5), click('720p')), 8)
    step('not-full', lambda: key('{ESC}'), 2)
    step('credits', lambda: (wake(), mouse.click(coords=line(.9))), 3)
    step('closed', lambda: key('{ESC}'), 3)
    click('TV Shows'); time.sleep(3); click('Night Ferry'); time.sleep(3)
    step('episode', lambda: click('Play S1'), 8)
    step('episodes', lambda: key('e'), 3)
    step('next-card', lambda: (key('e'), wake(), mouse.click(coords=line(.9))), 3)
    step('after-end', lambda: (wake(), mouse.click(coords=line(.985))), 9)
    step('next-playing', lambda: None, 12)
    step('left', lambda: key('{ESC}'), 3)
def line(f):
    for e in win.descendants(title='Position'):
        b = e.rectangle()
        if b.width() > 100: return (int(b.left + b.width() * f), b.mid_point().y)
    raise LookupError('timeline')
def hover_line(f): x, y = line(f); mouse.move((x - 4, y)); time.sleep(.1); mouse.move((x, y))

def update():
    step('offer', lambda: find('Install and Reopen'), .5)
    step('downloading', lambda: click('Install and Reopen'), 1.5)
    for _ in range(180):
        if proc.poll() is not None: break
        time.sleep(1)
    if proc.poll() is None: raise SystemExit('the old app is still open')
    print('the old app closed')
    exe = os.path.join(os.environ['LOCALAPPDATA'], 'Programs', 'Wren TV', 'WrenTV.exe')
    for _ in range(120):
        if os.path.exists(exe): break
        time.sleep(1)
    time.sleep(12)
    import win32api
    v = win32api.GetFileVersionInfo(exe, '\\'); print('installed', v['FileVersionMS'] >> 16, v['FileVersionMS'] & 65535, v['FileVersionLS'] >> 16)
    ImageGrab.grab().save(os.path.join(OUT, 'update-after.png'))

def live():
    step('overview', lambda: click('Live TV'), 6)
    step('overview-down', lambda: wheel(-6))
    step('guide', lambda: (wheel(20), click('Guide')), 5)
    step('guide-down', lambda: wheel(-4))
    step('later', lambda: click('Later'))
    step('sports', lambda: click('Sports'), 2)
    step('search', lambda: (click('Search channels'), keyboard.send_keys('desk')), 2)
    step('watch', lambda: (click('Watch live'), time.sleep(12), pointer('hidden')), .3)
    step('controls', lambda: wake(), .5)
    step('channels', lambda: key('l'), 2)
    step('up', lambda: (key('l'), key('{DOWN}')), 10)
    step('left', lambda: key('{ESC}'), 4)

try:
    time.sleep(6)
    for _ in range(20):
        if any(n == 'Account' or n == 'Install and Reopen' for n, _ in seen()): break
        time.sleep(1)
    shot('start')
    globals()[PART]()
except BaseException as e:
    traceback.print_exc(); failed.append(repr(e))
    try: shot('END')
    except BaseException: pass
print('\n'.join(['---', f'{count} pictures', *failed]))
print(os.listdir(os.path.join(os.environ['LOCALAPPDATA'], 'Wren TV')))
log = os.path.join(os.environ['LOCALAPPDATA'], 'Wren TV', 'log.txt')
if os.path.exists(log): print('--- the app\'s log\n' + open(log, encoding='utf-8').read()[-9000:])
if proc.poll() is None: proc.kill()
sys.exit(1 if failed else 0)
