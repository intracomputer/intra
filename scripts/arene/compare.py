"""compare.py <out> [<component,…>]: arene's picture | ours | where they differ, worst first. Needs Pillow.
A letter is drawn a little differently by the two, so both are blurred by a pixel and small differences do not count."""
import sys,os,glob
from multiprocessing import Pool
from PIL import Image,ImageChops,ImageFilter

def far(a,b):
    """How far apart two pictures are, as grey: the most of the three colours."""
    r,g,bl=ImageChops.difference(a,b).split(); return ImageChops.lighter(ImageChops.lighter(r,g),bl)
def over(i,n): return i.point(lambda v:255 if v>n else 0)
def count(i): return i.histogram()[255]

def pair(job):
    out,name,c=job
    a,b=f"{out}/theirs/{name}.png",f"{out}/ours/{name}.png"
    if not os.path.exists(b): return (999,0,name,c,"not drawn")
    A=Image.open(a).convert("RGB"); B=Image.open(b).convert("RGB")
    full=B; B=B.crop((0,0,A.width,A.height)) if B.width>=A.width else Image.new("RGB",A.size,"magenta")
    d=far(A.filter(ImageFilter.BoxBlur(1)),B.filter(ImageFilter.BoxBlur(1))); m=over(d,14); box=m.getbbox()
    # What ours draws below the end of theirs.
    low=full.crop((0,A.height,full.width,full.height)); spill=0
    if low.height>0:
        end=over(far(low,Image.new("RGB",low.size,low.getpixel((low.width-1,low.height-1)))),6).getbbox(); spill=end[3]//2 if end else 0
    # Share of what is drawn that differs.
    ink=count(over(far(A,Image.new("RGB",A.size,A.getpixel((2,2)))),6)); share=100*count(m)/max(ink,400)
    at=tuple(v//2-12 for v in box) if box else ()
    big=max((v for v,n in enumerate(d.histogram()) if n),default=0)
    said=f"in {at}"+(f", {spill} below" if spill else "")
    sheet=Image.new("RGB",(A.width*3+40,A.height),(90,90,90))
    sheet.paste(A,(0,0)); sheet.paste(B,(A.width+20,0)); sheet.paste(d.point(lambda v:min(255,v*3)),(2*A.width+40,0))
    sheet.save(f"{out}/diff/{name}.png",compress_level=1)
    return (share+spill,big,name,c,said)

if __name__=="__main__":
    out=sys.argv[1]; only=sys.argv[2].split(",") if len(sys.argv)>2 else None; jobs=[]
    os.makedirs(out+"/diff",exist_ok=True)
    for j in sorted(glob.glob(out+"/jobs-*.tsv")):
        c=os.path.basename(j)[5:-4]
        if only and c not in only: continue
        for l in open(j):
            f=l.rstrip("\n").split("\t")
            if len(f)>3: jobs.append((out,f"{f[1]}@{f[2]}-{f[3]}",c))
    with Pool(5) as pool: rows=pool.map(pair,jobs,chunksize=8)
    rows.sort(reverse=True)
    bad=[r for r in rows if r[0]>=1.5]
    print(f"{len(rows)} pairs, {len(bad)} differ")
    for r in bad[:int(os.environ.get('N','60'))]: print(f"{r[0]:7.1f}% by {r[1]:5.0f}  {r[2]:52} {r[4]}")
