# Makes a small library of made-up titles, starts the pretend catalog and a
# Wren TV server on this machine, and signs the Windows app in to it.
#   python start.py <work folder> <server program> <seed program>
import datetime as dt, json, os, shutil, subprocess, sys, time, urllib.request as u
W, SERVER, SEED = (os.path.abspath(p) for p in sys.argv[1:4])
HERE = os.path.dirname(os.path.abspath(__file__))
B = 'http://127.0.0.1:32710'
MEDIA = os.path.join(W, 'media')
YEAR = dt.date.today().year
MOVIES = [('Harbor Lights', -90), ('The Long Field', -2600), ('Paper Moons', -1200), ('Winter Signal', -60), ('A Quiet Arithmetic', -700), ('Last Train to Elm', -30), ('Copperline', -45), ('The Cartographer', -400)]
# More, so that the watchlist is long enough for its grid.
MORE = [('Gull Point', -3100), ('The Ninth Bell', -2200), ('Small Hours', -1500), ('Ember and Salt', -950), ('An Honest Map', -820), ('Driftwood', -300)]
SHOWS = [('Night Ferry', 6), ('Quiet Orbit', 6), ('Salt Road', 4), ('The Glass Orchard', 4)]
os.makedirs(W, exist_ok=True)

def run(*a): subprocess.run(a, check=True)

# One film with everything in it: two sound tracks, two subtitles, chapters.
def video(path, seconds, size, everything):
    subs, args = [], ['-f', 'lavfi', '-i', f'testsrc2=s={size}:r=24:d={seconds}', '-f', 'lavfi', '-i', f'sine=f=330:d={seconds}', '-f', 'lavfi', '-i', f'sine=f=220:d={seconds}']
    maps = ['-map', '0:v', '-map', '1:a', '-map', '2:a']
    for n, (code, line) in enumerate((('eng', 'Line {} of the English subtitles'), ('spa', 'Línea {} de los subtítulos'))):
        p = os.path.join(W, code + '.srt')
        with open(p, 'w', encoding='utf-8') as f:
            for i in range(seconds // 4): f.write(f'{i+1}\n00:{i*4//60:02}:{i*4%60:02},000 --> 00:{(i*4+3)//60:02}:{(i*4+3)%60:02},500\n{line.format(i+1)}\n\n')
        args += ['-i', p]; maps += ['-map', str(3 + n)]
    marks = [('Intro', 10, 40), ('The harbor', 40, seconds // 2), ('The storm', seconds // 2, seconds - 30), ('Credits', seconds - 30, seconds)]
    p = os.path.join(W, 'marks.txt')
    with open(p, 'w') as f:
        f.write(';FFMETADATA1\n[CHAPTER]\nTIMEBASE=1/1\nSTART=0\nEND=10\ntitle=Opening\n')
        for t, a, b in marks: f.write(f'[CHAPTER]\nTIMEBASE=1/1\nSTART={a}\nEND={b}\ntitle={t}\n')
    args += ['-f', 'ffmetadata', '-i', p]
    run('ffmpeg', '-y', '-loglevel', 'error', *args, *maps, '-map_metadata', '5', '-map_chapters', '5', '-c:v', 'libx264', '-preset', 'veryfast', '-pix_fmt', 'yuv420p', '-g', '48', '-c:a', 'aac', '-c:s', 'srt',
        '-metadata:s:a:0', 'language=eng', '-metadata:s:a:1', 'language=spa', '-metadata:s:s:0', 'language=eng', '-metadata:s:s:1', 'language=spa', path)

big, small = os.path.join(W, 'big.mkv'), os.path.join(W, 'small.mkv')
if not os.path.exists(small): video(big, 240, '1920x1080', True); video(small, 240, '1280x720', True)
for n, days in MOVIES + MORE:
    name = f'{n} ({(dt.date.today() + dt.timedelta(days=days)).year})'
    d = os.path.join(MEDIA, 'Movies', name); os.makedirs(d, exist_ok=True)
    shutil.copy(small if (n, days) in MORE else big, os.path.join(d, name + ' - 1080p.mkv'))
    if n in ('Harbor Lights', 'Copperline'): shutil.copy(small, os.path.join(d, name + ' - 720p.mkv'))
for n, eps in SHOWS:
    for s in (1, 2):
        d = os.path.join(MEDIA, 'Shows', n, f'Season {s:02}'); os.makedirs(d, exist_ok=True)
        for e in range(1, eps + 1): shutil.copy(small, os.path.join(d, f'{n} - S{s:02}E{e:02}.mkv'))

data, token = os.path.join(W, 'data'), os.path.join(W, 'token')
os.makedirs(data, exist_ok=True)
run(SEED, data, MEDIA, token)
apart = {'creationflags': 0x08000000} if os.name == 'nt' else {'start_new_session': True}
def start(name, args, env=None):
    log = open(os.path.join(W, name + '.log'), 'w')
    p = subprocess.Popen(args, stdin=subprocess.DEVNULL, stdout=log, stderr=log, env={**os.environ, **(env or {})}, **apart)
    open(os.path.join(W, name + '.pid'), 'w').write(str(p.pid))
start('fake', [sys.executable, os.path.join(HERE, 'fake.py')])
start('server', [SERVER, '-data', data], {'WRENTV_TMDB_API_KEY': 'demo', 'WRENTV_TMDB_URL': 'http://127.0.0.1:32711', 'WRENTV_TMDB_IMAGE_URL': 'http://127.0.0.1:32711/t/', 'WRENTV_REMOTE_ACCESS': 'false', 'WRENTV_LISTEN': '127.0.0.1:32710'})

def c(m, p, b=None, t=None):
    r = u.Request(B + p, method=m, data=json.dumps(b).encode() if b is not None else None, headers={'Content-Type': 'application/json', **({'Authorization': 'Bearer ' + t} if t else {})})
    d = u.urlopen(r, timeout=30).read(); return json.loads(d) if d else None
def tried(*a):
    try: return c(*a)
    except Exception as e: print('!', a[:2], e, getattr(e, 'read', lambda: b'')()[:200])
for _ in range(60):
    try: c('GET', '/api/health'); break
    except Exception: time.sleep(.5)
t = open(token).read().strip()
items = lambda r: r.get('items', r) if isinstance(r, dict) else r
L = c('GET', '/api/libraries', None, t)
for l in L: tried('POST', f"/api/libraries/{l['id']}/scan", {}, t)
for _ in range(40):
    time.sleep(1.5); L = c('GET', '/api/libraries', None, t)
    if all((l.get('itemCount') or 0) >= (len(MOVIES + MORE) if l['type'] == 'movies' else 4) for l in L): break
print([(l['name'], l.get('itemCount')) for l in L])
time.sleep(6)
I = {i.get('title') or i.get('name'): i for l in L for i in items(c('GET', f"/api/libraries/{l['id']}/items?limit=50", None, t))}
print({k: bool(v.get('posterPath')) for k, v in I.items()})
for n, f in [('Last Train to Elm', .67), ('Copperline', .21)]: tried('POST', f"/api/items/{I[n]['id']}/progress", {'position': 240 * f, 'duration': 240, 'state': 'paused'}, t)
s = items(c('GET', f"/api/items/{I['Night Ferry']['id']}/children", None, t))
e = items(c('GET', f"/api/items/{s[0]['id']}/children", None, t))
tried('POST', f"/api/items/{e[1]['id']}/progress", {'position': 60, 'duration': 240, 'state': 'paused'}, t)
for n in ['Salt Road'] + [n for n, _ in MORE + MOVIES]: tried('PUT', f"/api/items/{I[n]['id']}/watchlist", {}, t)
tried('POST', f"/api/items/{I['Driftwood']['id']}/watched", {'watched': True}, t)
for name, m in [('Rainy Sunday', ['Paper Moons', 'The Long Field', 'A Quiet Arithmetic']), ('By the Water', ['Harbor Lights', 'Winter Signal'])]: tried('POST', '/api/collections', {'name': name, 'itemIds': [I[x]['id'] for x in m]}, t)
main = c('GET', '/api/me/profiles', None, t)['profiles'][0]
tried('PATCH', '/api/me/profiles/' + main['id'], {'name': 'Robin', 'avatar': 'fuzz'}, t)
for p in [{'name': 'Sam', 'avatar': 'disco'}, {'name': 'Milo', 'avatar': 'oogle', 'kids': True, 'kidsRating': 'PG'}]: tried('POST', '/api/me/profiles', p, t)
tried('POST', '/api/admin/livetv/refresh', {}, t)
for _ in range(20):
    time.sleep(1); ch = c('GET', '/api/livetv/channels', None, t)
    if len(ch['channels']) >= 40: break
print('channels', len(ch['channels']))
for x in ch['channels'][:2]: tried('PUT', '/api/livetv/favorites/' + x['id'], {'favorite': True}, t)
print('overview', [(x['title'], len(x['tiles'])) for x in items(tried('GET', '/api/livetv/overview', None, t) or {}).get('shelves', [])] if True else '')

if os.name == 'nt':
    # The app keeps its sign-in encrypted for this Windows user.
    d = os.path.join(os.environ['LOCALAPPDATA'], 'Wren TV'); os.makedirs(d, exist_ok=True)
    json.dump({'serverURL': B + '/'}, open(os.path.join(d, 'settings.json'), 'w'))
    import win32crypt
    open(os.path.join(d, 'secrets.bin'), 'wb').write(win32crypt.CryptProtectData(json.dumps({B + '/': t}).encode(), None, None, None, None, 0))
print('ready')
