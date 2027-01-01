# A pretend TMDB and TV provider for trying the Windows app: made-up titles,
# artwork drawn here, and channels that show a test picture. Nothing in it is
# real, and it only listens on this machine.
import io,subprocess
from PIL import Image,ImageDraw,ImageFont
import json,re,datetime as dt
from http.server import ThreadingHTTPServer,BaseHTTPRequestHandler
from urllib.parse import urlparse,parse_qs
import os
G=[(18,'Drama'),(878,'Science Fiction'),(12,'Adventure'),(9648,'Mystery'),(10749,'Romance')]
NAMES=['Mara Ellison','Theo Vance','Ines Calloway','Jonah Reyes','Priya Lindqvist','Oscar Bramley']
def credits(i): return {'cast':[{'id':9000+(i+k)%6,'name':NAMES[(i+k)%6],'character':c,'order':k,'profile_path':None} for k,c in enumerate(['June','Captain Hale','Wren','The Keeper'])],'crew':[{'id':9010,'name':'Dana Okafor','job':'Director','department':'Directing'}]}
def gen(i): return [{'id':a,'name':b} for a,b in (G[i%5],G[(i+2)%5])]
T=dt.date.today()
# name, weekday offset, episodes per week, start offset days, season length
SHOWS=[('Night Ferry',0,1,-21,8),('Quiet Orbit',1,1,1,10),('Salt Road',2,1,-54,9),('The Glass Orchard',3,2,-10,12),('Northbound',4,1,4,6),('Paper Kingdom',5,1,-30,8),('Low Tide',1,1,-20,10),('The Understudy',5,3,-9,24)]
MOVIES=[('Harbor Lights',-90),('The Long Field',-2600),('Paper Moons',-1200),('Winter Signal',-60),('A Quiet Arithmetic',-700),('Last Train to Elm',-30),('Copperline',-45),('The Cartographer',-400)]\
  +[('Gull Point',-3100),('The Ninth Bell',-2200),('Small Hours',-1500),('Ember and Salt',-950),('An Honest Map',-820),('Driftwood',-300)]
EPN=['Pilot','Undertow','The Long Way Round','Static','What the River Kept','Open Water','A Small Fire','Homecoming','Second Sun','The Lighthouse','Crossing','Departures']
def show(i):
    n=SHOWS[i][0]; return {'id':100+i,'name':n,'original_name':n,'overview':f'{n} follows a small crew whose quiet work turns into something much larger than any of them planned.','first_air_date':str(T-dt.timedelta(days=700)),'poster_path':f'/p{i+8}.jpg','backdrop_path':f'/b{i+8}.jpg','vote_average':7.1+i/10,'popularity':90-i,'vote_count':900,'media_type':'tv','genre_ids':[g['id'] for g in gen(i)],'credits':credits(i),'aggregate_credits':{'cast':[]},'genres':gen(i),'episode_run_time':[48],'status':'Returning Series','seasons':[{'season_number':s,'name':f'Season {s}','overview':'','poster_path':f'/p{i+8}.jpg','air_date':eps(i,s)[0]['air_date']} for s in (1,2)],'last_episode_to_air':{'season_number':2},'next_episode_to_air':{'season_number':2,'air_date':str(T+dt.timedelta(days=2))},'external_ids':{'imdb_id':f'tt90000{i}'},'content_ratings':{'results':[{'iso_3166_1':'US','rating':'TV-14'}]},'images':{'logos':[{'file_path':f'/l{i+8}.png','iso_639_1':'en','vote_average':8,'width':1000,'height':400}]}}
def eps(i,s):
    _,_,per,off,ln=SHOWS[i]; start=T+dt.timedelta(days=off-(400 if s==1 else 0)); 
    return [{'episode_number':k+1,'season_number':s,'name':EPN[k%12],'overview':'An old debt surfaces, and the crew has one night to settle it before the harbor closes.','air_date':str(start+dt.timedelta(days=7*(k//per)+(k%per))),'still_path':f'/b{(i*3+k*5)%16}.jpg','runtime':48,'vote_average':7.4} for k in range(ln)]
def movie(i):
    n,o=MOVIES[i]; a=i if i<8 else i+8; d=str(T+dt.timedelta(days=o)); return {'id':500+i,'title':n,'original_title':n,'overview':f'{n} is the story of one decision and the many people who have to live with it.','tagline':'','release_date':d,'runtime':104+i*3 if i<8 else 66+i,'poster_path':f'/p{a}.jpg','backdrop_path':f'/b{a}.jpg','vote_average':6.8+i%8/10,'popularity':80-i,'vote_count':800,'media_type':'movie','genre_ids':[g['id'] for g in gen(i)],'imdb_id':f'tt80000{i}','credits':credits(i),'genres':gen(i),'release_dates':{'results':[{'iso_3166_1':'US','release_dates':[{'certification':'PG-13','type':4,'release_date':d+'T00:00:00.000Z'}]}]},'images':{'logos':[{'file_path':f'/l{a}.png','iso_639_1':'en','vote_average':8,'width':1000,'height':400}]}}
def pick(q,L,f):
    q=q.lower(); return [f(i) for i,x in enumerate(L) if q in x[0].lower() or x[0].lower() in q]
INK=[('#0b1d3a','#e8825a'),('#5a3a12','#f2b45c'),('#1b1440','#7a4a9c'),('#0e2a3c','#a9d3de'),('#2b2f45','#d9a08a'),('#3b1230','#f0744e'),('#6e1f12','#f4a14b'),('#1d3b2f','#d8c98a')]
# The pictures: eight movies, the shows, then the other movies.
ALL=[m[0] for m in MOVIES[:8]]+[s[0] for s in SHOWS]+[m[0] for m in MOVIES[8:]]
ART={}
def font(n):
    try: return ImageFont.truetype('georgiab.ttf',n)
    except OSError: return ImageFont.load_default(n)
def art(name):
    if name in ART: return ART[name]
    kind,i=name[0],int(re.sub(r'\D','',name)); title=ALL[i%len(ALL)]; out=io.BytesIO()
    if kind=='l':
        im=Image.new('RGBA',(1000,240),(0,0,0,0)); ImageDraw.Draw(im).text((500,120),title,font=font(110),fill='#fff6e6',anchor='mm')
        im.crop(im.getbbox()).save(out,'PNG')
    else:
        w,h=(500,750) if kind=='p' else (1280,720)
        a,b=[tuple(int(c[k:k+2],16) for k in (1,3,5)) for c in INK[i%8]]
        im=Image.new('RGB',(1,h)); [im.putpixel((0,y),tuple(int(a[k]+(b[k]-a[k])*y/h) for k in range(3))) for y in range(h)]
        im=im.resize((w,h)); d=ImageDraw.Draw(im); r=w//5; x,y=int(w*(.35 if kind=='p' else .7)),int(h*.38)
        d.ellipse((x-r//2,y-r//2,x+r//2,y+r//2),fill='#ffe3b0')
        for j in range(3): d.polygon([(0,h),(0,int(h*(.66+.1*j)))]+[(int(w*k/6),int(h*(.6+.1*j+.05*((k*(i+3)+j)%3)))) for k in range(1,7)]+[(w,h)],fill=tuple(int(c*(.7-.2*j)) for c in a))
        if kind=='p': d.text((w//2,int(h*.86)),title.replace(' ','\n',1),font=font(58),fill='#fff6e6',anchor='mm',align='center')
        im.save(out,'JPEG',quality=88)
    ART[name]=out.getvalue(); return ART[name]
CH=[('Harbor News','News'),('City Desk','News'),('Field Sports','Sports'),('Court One','Sports'),('Film Box','Movies'),('Second Reel','Movies'),('Little Boats','Kids'),('Night Radio','Music')]+[(f'Local {n}','Local') for n in range(1,41)]
ON=['The Morning Boats','Open Kitchen','Tide Tables','Cup Final Replay','Letters Home','The Long Quiz','Small Repairs','Evening Desk']
def m3u(): return '#EXTM3U url-tvg="http://127.0.0.1:32711/guide.xml"\n'+''.join(f'#EXTINF:-1 tvg-id="c{i}" tvg-chno="{i+2}" tvg-logo="http://127.0.0.1:32711/l{i%16}.png" group-title="{g}",{n}\nhttp://127.0.0.1:32711/tv/live/{i}.ts\n' for i,(n,g) in enumerate(CH))
def guide():
    t0=dt.datetime.now(dt.timezone.utc).replace(minute=0,second=0,microsecond=0)-dt.timedelta(hours=1); f='%Y%m%d%H%M%S +0000'; o=['<?xml version="1.0"?><tv>']
    for i,(n,_) in enumerate(CH): o.append(f'<channel id="c{i}"><display-name>{n}</display-name></channel>')
    for i in range(len(CH)):
        t=t0; k=i
        while t<t0+dt.timedelta(hours=26):
            e=t+dt.timedelta(minutes=[30,60,90,45][k%4]); o.append(f'<programme start="{t.strftime(f)}" stop="{e.strftime(f)}" channel="c{i}"><title>{ON[k%8]}</title><sub-title>{EPN[k%12]}</sub-title><desc>A made-up programme about boats, weather and the people who watch both.</desc>{"<new/>" if k%3==0 else ""}</programme>'); t=e; k+=1
    return ''.join(o)+'</tv>'
class H(BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def do_GET(self):
        u=urlparse(self.path); p=u.path; q=parse_qs(u.query).get('query',[''])[0]
        m=re.search(r'/([bpl]\d+\.(?:jpg|png))$',p)
        if m:
            b=art(m[1]); self.send_response(200); self.send_header('Content-Type','image/png' if m[1][0]=='l' else 'image/jpeg'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b); return
        if p in('/list.m3u','/guide.xml'):
            b=(m3u() if p=='/list.m3u' else guide()).encode(); self.send_response(200); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b); return
        if m:=re.match(r'/tv/live/(\d+)\.ts$',p):
            self.send_response(200); self.send_header('Content-Type','video/mp2t'); self.end_headers()
            f=subprocess.Popen(['ffmpeg','-loglevel','error','-re','-f','lavfi','-i','testsrc2=s=1280x720:r=30','-f','lavfi','-i',f'sine=f={220+int(m[1])*20}','-c:v','libx264','-preset','ultrafast','-tune','zerolatency','-pix_fmt','yuv420p','-g','60','-b:v','2M','-c:a','aac','-f','mpegts','-'],stdout=subprocess.PIPE)
            try:
                while d:=f.stdout.read(18800): self.wfile.write(d)
            except OSError: pass
            finally: f.kill()
            return
        r={'results':[],'page':1,'total_pages':1}
        if p=='/search/tv': r['results']=pick(q,SHOWS,show)
        elif p=='/search/movie': r['results']=pick(q,MOVIES,movie)
        elif p=='/search/multi': r['results']=pick(q,SHOWS,show)+pick(q,MOVIES,movie)
        elif p=='/trending/all/week': r['results']=[show(i) for i in range(8)]+[movie(i) for i in range(8)]
        elif (m:=re.match(r'/tv/(\d+)/season/(\d+)$',p)) and 100<=int(m[1])<108: i=int(m[1])-100;s=int(m[2]); r={'season_number':s,'name':f'Season {s}','overview':'','poster_path':f'/p{i+8}.jpg','air_date':eps(i,s)[0]['air_date'],'episodes':eps(i,s)}
        elif (m:=re.match(r'/tv/(\d+)$',p)) and 100<=int(m[1])<108: r=show(int(m[1])-100)
        elif (m:=re.match(r'/movie/(\d+)$',p)) and 500<=int(m[1])<500+len(MOVIES): r=movie(int(m[1])-500)
        elif p.startswith('/genre/'): r={'genres':[{'id':a,'name':b} for a,b in G]}
        elif '/tv' in p: r['results']=[show(i) for i in range(8)]
        elif '/movie' in p: r['results']=[movie(i) for i in range(8)]
        b=json.dumps(r).encode(); self.send_response(200); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
ThreadingHTTPServer(('127.0.0.1',32711),H).serve_forever()

