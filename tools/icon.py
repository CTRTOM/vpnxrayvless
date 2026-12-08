from PIL import Image, ImageDraw
S=1024
def make(size, rounded=True, bg=True):
    im=Image.new('RGBA',(S,S),(0,0,0,0))
    d=ImageDraw.Draw(im)
    if bg:
        # vertical gradient
        grad=Image.new('RGBA',(S,S))
        gd=ImageDraw.Draw(grad)
        for y in range(S):
            t=y/S
            c=(int(40+(20-40)*t),int(110+(60-110)*t),int(255+(200-255)*t),255)
            gd.line([(0,y),(S,y)],fill=c)
        mask=Image.new('L',(S,S),0)
        ImageDraw.Draw(mask).rounded_rectangle([0,0,S-1,S-1],radius=230 if rounded else 0,fill=255)
        im.paste(grad,(0,0),mask)
    # shield
    w=S*0.56; cx=S/2; top=S*0.2
    pts=[(cx-w/2,top+40),(cx,top),(cx+w/2,top+40),(cx+w/2,top+w*0.62),(cx,top+w*1.08),(cx-w/2,top+w*0.62)]
    d.polygon(pts,fill=(255,255,255,255))
    # X
    col=(37,95,230,255); r=w*0.13; cy=top+w*0.42
    d.ellipse([cx-r,cy-r,cx+r,cy+r],fill=col)
    d.polygon([(cx-r*0.45,cy),(cx+r*0.45,cy),(cx+r*0.8,cy+w*0.36),(cx-r*0.8,cy+w*0.36)],fill=col)
    return im.resize((size,size),Image.LANCZOS)
make(256).save('assets/icon.png')
make(512).save('assets/icon-512.png')
import os
for dens,sz in {'mdpi':48,'hdpi':72,'xhdpi':96,'xxhdpi':144,'xxxhdpi':192}.items():
    p=f'android/app/src/main/res/mipmap-{dens}'; os.makedirs(p,exist_ok=True)
    make(sz).save(p+'/ic_launcher.png')
# notification icon (white silhouette)
for dens,sz in {'mdpi':24,'hdpi':36,'xhdpi':48,'xxhdpi':72,'xxxhdpi':96}.items():
    p=f'android/app/src/main/res/drawable-{dens}'; os.makedirs(p,exist_ok=True)
    im=make(sz,bg=False)
    im.save(p+'/ic_stat.png')
