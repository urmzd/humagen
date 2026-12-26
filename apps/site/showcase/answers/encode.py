# Joins each recording into a short clip, 1.7 times as fast as it ran, and keeps the last picture. encode.py <site folder>
import glob,json,os,subprocess,sys
from concurrent.futures import ThreadPoolExecutor
W=sys.argv[1]; here=os.path.dirname(os.path.abspath(__file__)); FAST=1.7; FPS=30
def one(a):
    e,t,s=a; D=f'{here}/rec/{e}-{t}-{s}'; log=json.load(open(D+'/log.json')); f=sorted(glob.glob(D+'/[0-9]*.jpg')); ms=[int(os.path.basename(x)[:-4]) for x in f]; end=log['done']+700
    keep=[(x,m) for x,m in zip(f,ms) if m<=end]; n=int(end/FAST/1000*FPS); lst=[]
    for i in range(n):
        at=i/FPS*1000*FAST; lst.append([x for x,m in keep if m<=at][-1] if any(m<=at for _,m in keep) else keep[0][0])
    p=f'{D}/list.txt'; open(p,'w').write(''.join(f"file '{x}'\nduration {1/FPS}\n" for x in lst)+f"file '{lst[-1]}'\n")
    # the wide picture keeps the conversation and leaves out the rail of icons beside it
    crop='crop=1880:1160:100:20' if s=='wide' else 'crop=780:1280:0:0'
    out=f'{W}/public/demo/{e}-{t}-{s}.mp4'
    subprocess.run(['ffmpeg','-nostdin','-v','error','-y','-f','concat','-safe','0','-i',p,'-vf',f'{crop},fps={FPS}','-c:v','libx264','-preset','slow','-crf','24','-pix_fmt','yuv420p','-an','-movflags','+faststart',out],check=True)
    subprocess.run(['ffmpeg','-nostdin','-v','error','-y','-i',D+'/end.png','-vf',crop,'-frames:v','1',f'{W}/src/assets/demo/{e}-{t}-{s}.png'],check=True); return out,os.path.getsize(out)//1000,round(n/FPS,1)
with ThreadPoolExecutor(6) as x:
    for r in x.map(one,[(e,t,s) for e in ('signups','renewal','library') for t in ('dark','light') for s in ('wide','phone')]): print(*r)
