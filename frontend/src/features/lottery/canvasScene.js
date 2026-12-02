export function createCanvasScene() {
  const W = 420, H = 530, CX = 210, CY = 205, R = 139;
  const clamp = (v, a = 0, b = 1) => Math.max(a, Math.min(b, v));
  const ease = t => 1 - (1 - clamp(t)) ** 3;
  const themes = {
    dark: {
      capsules: [['#b9eff6','#299ab7','#176177'],['#c4f7e6','#35ad89','#217264'],['#eefaff','#8ca6b5','#4f6b80'],['#d3e4ed','#728b9c','#3c5364']],
      capsuleHighlight:'#f6fdff',capsuleOutline:'#c3eaf1',capsuleSeam:'#d9f5fa',capsuleBadge:'#edfaff',capsuleText:'#234255',capsuleShadow:'rgba(4,7,12,.4)',
      lever:['#476579','#e5f3f8','#6f8e9d'],knob:['#f5ffff','#89f6ff','#167b84'],leverHub:'#80bdc9',leverCore:'#153446',
      glass:'rgba(137,246,255,.035)',glassSheen:['rgba(237,250,255,.24)','rgba(137,246,255,0)','rgba(210,244,250,.04)','rgba(137,246,255,.2)'],glassRim:'#5fc4d4',glassArc:'rgba(237,250,255,.8)',glassReflection:'rgba(237,250,255,.55)',
      body:['#0a1826','#2b4357','#405a6b','#172c3b','#07111a'],bodyRim:'#5fc4d4',bodyTrim:['#e4f5fb','#7895a3'],baseShadow:'#09212c',base:['#688c9d','#1e5368','#07111a'],doorRim:'#5fc4d4',door:['#0a1826','#04070c'],
      light:'#89f6ff',lightIdle:'#52b5ba',lightGlow:'#89f6ff',lidTrim:['#d7edf5','#8eaab8','#446274'],lid:['#a9cad9','#476579','#122c3d'],lidTop:['#f2fbff','#98bdcc'],lidKnob:'#b8d8e3',brand:'#b8d8e3',
      dispenseShadow:'rgba(82,226,183,.18)',dispenseGlow:'137,246,255',revealGlow:'rgba(82,226,183,.2)',revealMissGlow:'rgba(137,246,255,.12)',reveal:['#132d40','#07111a'],revealMiss:['#102433','#07111a'],revealRim:'#52e2b7',revealMissRim:'#1e5368',revealLabel:'#b8d8e3',revealPrize:'#89f6ff',revealMissText:'#edfaff',revealFooter:'#82a7b5',
      confetti:['#89f6ff','#52e2b7','#5fc4d4','#b8d8e3','#52e2b7','#89f6ff','#f7c56a'],ambient:'rgba(137,246,255,.08)',groundGlow:'rgba(82,226,183,.08)',groundShadow:'rgba(4,7,12,.35)'
    },
    light: {
      capsules: [['#d9f6ff','#54b9db','#2385aa'],['#d6faed','#68c6a8','#2d9579'],['#fff','#c5dbe6','#8faebb'],['#eaf4fa','#a4c4d4','#6f94a9']],
      capsuleHighlight:'#fff',capsuleOutline:'#a8d5e3',capsuleSeam:'#f1fbff',capsuleBadge:'#fff',capsuleText:'#234255',capsuleShadow:'rgba(28,74,98,.22)',
      lever:['#7d9faf','#fff','#95b7c6'],knob:['#fff','#6dd9e9','#1596ad'],leverHub:'#8dc3d9',leverCore:'#dceef8',
      glass:'rgba(14,165,233,.025)',glassSheen:['rgba(255,255,255,.5)','rgba(14,165,233,0)','rgba(237,250,255,.05)','rgba(14,165,233,.1)'],glassRim:'#77b5cb',glassArc:'rgba(255,255,255,.95)',glassReflection:'rgba(255,255,255,.88)',
      body:['#dceef8','#fff','#f2f9fd','#bdd5e1','#8daebf'],bodyRim:'#5c98b1',bodyTrim:['#fff','#b5d9e8'],baseShadow:'#bdd5e1',base:['#dceef8','#8dc3d9','#4f7890'],doorRim:'#77b5cb',door:['#244657','#0b2432'],
      light:'#0ea5e9',lightIdle:'#78b9cc',lightGlow:'#0ea5e9',lidTrim:['#fff','#d4e8f1','#95b7c6'],lid:['#edf8ff','#c3dce8','#789caf'],lidTop:['#fff','#dceef8'],lidKnob:'#edf8ff',brand:'#31556b',
      dispenseShadow:'rgba(14,165,233,.14)',dispenseGlow:'14,165,233',revealGlow:'rgba(16,185,129,.13)',revealMissGlow:'rgba(14,165,233,.1)',reveal:['#fff','#edf8ff'],revealMiss:['#fbfdff','#edf8ff'],revealRim:'#10b981',revealMissRim:'#8dc3d9',revealLabel:'#496174',revealPrize:'#067c9e',revealMissText:'#132337',revealFooter:'#496174',
      confetti:['#0ea5e9','#10b981','#5fc4d4','#8dc3d9','#10b981','#38b6d5','#d7a340'],ambient:'rgba(14,165,233,.06)',groundGlow:'rgba(16,185,129,.06)',groundShadow:'rgba(49,85,107,.16)'
    }
  };
  const goldCapsule = ['#ffecb1','#e7aa48','#bd7838'];
  let theme = themes.dark;
  function setTheme(mode) {
    const selected = mode === 'light' ? 'light' : 'dark';
    theme = themes[selected];return selected;
  }

  function path(ctx, x, y, w, h, radius = 8) { ctx.beginPath();ctx.roundRect(x,y,w,h,radius); }
  function ellipse(ctx, x, y, rx, ry, fill) { ctx.beginPath();ctx.ellipse(x,y,rx,ry,0,0,Math.PI*2);ctx.fillStyle=fill;ctx.fill(); }
  function gradient(ctx, x0, y0, x1, y1, colors) {
    const g=ctx.createLinearGradient(x0,y0,x1,y1);colors.forEach((c,i)=>g.addColorStop(i/(colors.length-1),c));return g;
  }
  function glow(ctx, x, y, radius, color) {
    const g=ctx.createRadialGradient(x,y,0,x,y,radius);g.addColorStop(0,color);g.addColorStop(1,'rgba(14,165,233,0)');ellipse(ctx,x,y,radius,radius,g);
  }
  function stroke(ctx, color, width) { ctx.strokeStyle=color;ctx.lineWidth=width;ctx.stroke(); }
  function makeScene() {
    const balls=[];
    for(let i=0;i<17;i++){
      const row=Math.floor(i/5),col=i%5;
      balls.push({x:CX+(col-2)*43+(row%2)*13,y:CY-5+row*36,r:19+(i%3),vx:0,vy:0,a:i*.65,spin:0,color:i%4,label:String(i+1).padStart(2,'0')});
    }
    const scene={balls,t:0,collisions:0,wallHits:0};
    for(let i=0;i<240;i++)step(scene,1/120,false,0);
    scene.t=0;return scene;
  }
  function step(scene, dt, mixing, time) {
    const h=Math.min(dt,1/60),balls=scene.balls;
    balls.forEach((b,i)=>{
      b.vy+=550*h;
      if(mixing){
        const dx=b.x-CX,dy=b.y-CY;
        b.vx+=(-dy*7+Math.sin(time*8+i*1.9)*290)*h;
        b.vy+=(dx*7-460+Math.cos(time*7+i*2.7)*270)*h;
        b.vx*=.998;b.vy*=.998;
        const speed=Math.hypot(b.vx,b.vy);if(speed>370){b.vx*=370/speed;b.vy*=370/speed;}
      }else{b.vx*=.989;b.vy*=.998;}
      b.x+=b.vx*h;b.y+=b.vy*h;b.a+=(b.vx/100+b.spin)*h;
    });
    for(let pass=0;pass<3;pass++){
      collideBalls(scene);
      balls.forEach(b=>{
        const dx=b.x-CX,dy=b.y-CY,d=Math.hypot(dx,dy),limit=R-b.r-4;
        if(d<=limit)return;
        const nx=dx/d,ny=dy/d;b.x=CX+nx*limit;b.y=CY+ny*limit;
        const velocity=b.vx*nx+b.vy*ny;
        if(velocity>0){b.vx-=(1.72*velocity)*nx;b.vy-=(1.72*velocity)*ny;b.spin=b.vx/130;scene.wallHits++;}
      });
    }
    scene.t+=h;
  }
  function collideBalls(scene) {
    const balls=scene.balls;
    for(let i=0;i<balls.length;i++)for(let j=i+1;j<balls.length;j++){
      const a=balls[i],b=balls[j],dx=b.x-a.x,dy=b.y-a.y,d=Math.hypot(dx,dy),min=a.r+b.r;
      if(d>=min||d<.001)continue;
      const nx=dx/d,ny=dy/d,overlap=(min-d)*.505;
      a.x-=nx*overlap;a.y-=ny*overlap;b.x+=nx*overlap;b.y+=ny*overlap;
      const impact=(b.vx-a.vx)*nx+(b.vy-a.vy)*ny;
      if(impact<0){const impulse=-impact*.88;a.vx-=impulse*nx;a.vy-=impulse*ny;b.vx+=impulse*nx;b.vy+=impulse*ny;scene.collisions++;}
    }
  }
  function halfCapsule(ctx, r, top, palette, offset = 0, turn = 0) {
    ctx.save();ctx.translate(top?-offset*.55:0,top?-offset:0);ctx.rotate(top?-turn:0);
    ctx.beginPath();ctx.arc(0,0,r,top?Math.PI:0,top?Math.PI*2:Math.PI);ctx.closePath();
    ctx.fillStyle=top?gradient(ctx,-r,-r,r,0,[palette[0],theme.capsuleHighlight,palette[0]]):gradient(ctx,-r,0,r,r,[palette[1],palette[2]]);ctx.fill();stroke(ctx,theme.capsuleOutline,1);
    ctx.restore();
  }
  function capsule(ctx, x, y, r, angle, index, label, open = 0) {
    const p=label==='05'||label==='13'||label==='iC'?goldCapsule:theme.capsules[index%theme.capsules.length];
    ctx.save();ctx.translate(x,y);ctx.rotate(angle);
    ctx.shadowColor=theme.capsuleShadow;ctx.shadowBlur=4;ctx.shadowOffsetY=3;
    halfCapsule(ctx,r,true,p,open,open/110);ctx.shadowBlur=0;ctx.shadowOffsetY=0;halfCapsule(ctx,r,false,p);
    if(open<5){
      ctx.beginPath();ctx.moveTo(-r,0);ctx.lineTo(r,0);stroke(ctx,theme.capsuleSeam,2.2);
      ellipse(ctx,0,0,r*.39,r*.39,theme.capsuleBadge);ctx.fillStyle=theme.capsuleText;ctx.font='600 '+Math.round(r*.5)+'px "Microsoft YaHei",sans-serif';ctx.textAlign='center';ctx.textBaseline='middle';ctx.fillText(label,0,.5);
    }
    ctx.globalAlpha=.5;ellipse(ctx,-r*.3,-r*.5,r*.28,r*.11,'#fff');ctx.restore();
  }
  function drawLever(ctx, t) {
    const start=clamp(t/.55),returning=t>2.55?1-ease((t-2.55)/.45):1;
    const angle=(17+55*Math.sin(start*Math.PI/2)*returning)*Math.PI/180;
    ctx.save();ctx.translate(322,376);ctx.rotate(angle);
    ctx.beginPath();ctx.moveTo(0,0);ctx.lineTo(0,-86);ctx.strokeStyle=gradient(ctx,-4,0,4,0,theme.lever);ctx.lineWidth=9;ctx.lineCap='round';ctx.stroke();
    const g=ctx.createRadialGradient(-4,-92,1,0,-86,16);g.addColorStop(0,theme.knob[0]);g.addColorStop(.25,theme.knob[1]);g.addColorStop(1,theme.knob[2]);ellipse(ctx,0,-86,16,16,g);ctx.restore();
    ellipse(ctx,322,376,12,12,theme.leverHub);ellipse(ctx,322,376,6,6,theme.leverCore);
  }
  function drawGlobe(ctx, scene, t) {
    ctx.save();
    if(t>.4&&t<2.55)ctx.translate(Math.sin(t*22)*1.5,Math.sin(t*17)*.6);
    ctx.beginPath();ctx.arc(CX,CY,R,0,Math.PI*2);ctx.fillStyle=theme.glass;ctx.fill();
    ctx.save();ctx.clip();
    scene.balls.forEach(b=>capsule(ctx,b.x,b.y,b.r,b.a,b.color,b.label));
    const g=ctx.createLinearGradient(70,0,350,0);g.addColorStop(0,theme.glassSheen[0]);g.addColorStop(.3,theme.glassSheen[1]);g.addColorStop(.8,theme.glassSheen[2]);g.addColorStop(1,theme.glassSheen[3]);ctx.fillStyle=g;ctx.fillRect(60,58,300,300);ctx.restore();
    ctx.beginPath();ctx.arc(CX,CY,R,0,Math.PI*2);stroke(ctx,theme.glassRim,5);
    ctx.beginPath();ctx.arc(CX,CY,R-4,Math.PI*1.06,Math.PI*1.76);stroke(ctx,theme.glassArc,2);
    ctx.beginPath();ctx.ellipse(CX-10,CY-3,R-18,R-13,-.25,Math.PI*.92,Math.PI*1.25);stroke(ctx,theme.glassReflection,6);
    ctx.restore();
  }
  function drawCase(ctx, t) {
    ctx.save();
    path(ctx,79,329,262,96,[32,32,13,13]);ctx.fillStyle=gradient(ctx,79,0,341,0,theme.body);ctx.fill();stroke(ctx,theme.bodyRim,2.5);
    path(ctx,88,334,244,10,5);ctx.fillStyle=gradient(ctx,0,334,0,344,theme.bodyTrim);ctx.fill();
    ellipse(ctx,210,420,153,14,theme.baseShadow);ellipse(ctx,210,416,153,10,gradient(ctx,0,408,0,426,theme.base));
    path(ctx,174,365,72,58,[35,35,7,7]);ctx.fillStyle=theme.doorRim;ctx.fill();
    path(ctx,181,372,58,50,[27,27,4,4]);ctx.fillStyle=gradient(ctx,0,372,0,420,theme.door);ctx.fill();
    for(let i=0;i<8;i++){
      const x=i<4?96+i*17:273+(i-4)*17,active=t>.1&&t<3.2;
      ctx.shadowColor=theme.lightGlow;ctx.shadowBlur=active?(7+Math.sin(t*6-i)*4):3;ellipse(ctx,x,397,3.8,3.8,active?theme.light:theme.lightIdle);ctx.shadowBlur=0;
    }
    path(ctx,119,50,182,22,[40,40,5,5]);ctx.fillStyle=gradient(ctx,0,50,0,72,theme.lidTrim);ctx.fill();
    ellipse(ctx,210,49,81,13,gradient(ctx,0,36,0,61,theme.lid));
    ellipse(ctx,210,43,53,10,gradient(ctx,0,33,0,53,theme.lidTop));path(ctx,198,25,24,14,[10,10,2,2]);ctx.fillStyle=theme.lidKnob;ctx.fill();
    ctx.fillStyle=theme.brand;ctx.textAlign='center';ctx.textBaseline='middle';ctx.font='600 11px "Segoe UI",sans-serif';ctx.fillText('ICODE · LUCKY GACHA',210,356);ctx.restore();
  }
  function drawDispensed(ctx, t) {
    if(t<2.55)return;
    const progress=clamp((t-2.55)/.7),bounce=progress<.68?ease(progress/.68)*67:67-Math.sin((progress-.68)/.32*Math.PI)*13;
    const x=210+38*ease(progress),y=392+bounce,r=17+9*ease(progress);
    const open=ease((t-3.3)/.55)*53;
    ellipse(ctx,x,491,39*ease(progress),6,theme.dispenseShadow);
    if(open>0)glow(ctx,x,455,80,'rgba('+theme.dispenseGlow+','+(open/90)+')');
    capsule(ctx,x,y,r,Math.sin(progress*Math.PI*2)*.9*(1-progress),0,'iC',open);
  }
  function drawReveal(ctx, t, prize, won) {
    if(t<3.85)return;
    const p=ease((t-3.85)/.45);ctx.save();ctx.globalAlpha=p;ctx.translate(CX,190+22*(1-p));ctx.scale(.8+.2*p,.8+.2*p);
    glow(ctx,0,0,155,won?theme.revealGlow:theme.revealMissGlow);
    path(ctx,-113,-81,226,156,14);ctx.fillStyle=gradient(ctx,0,-80,0,76,won?theme.reveal:theme.revealMiss);ctx.fill();stroke(ctx,won?theme.revealRim:theme.revealMissRim,1.5);
    ctx.textAlign='center';ctx.textBaseline='middle';ctx.fillStyle=theme.revealLabel;ctx.font='12px "Microsoft YaHei",sans-serif';ctx.fillText(won?'恭喜获得':'下一次，也许就是你',0,-48);
    ctx.fillStyle=won?theme.revealPrize:theme.revealMissText;ctx.font='700 27px "Microsoft YaHei",sans-serif';ctx.fillText(prize,0,0,206);
    ctx.fillStyle=theme.revealFooter;ctx.font='12px "Microsoft YaHei",sans-serif';ctx.fillText(won?'好运抵达 · 奖品揭晓':'谢谢每一份热爱',0,43);ctx.restore();
    if(won&&t<5.2)drawConfetti(ctx,(t-3.85)/1.35);
  }
  function drawConfetti(ctx, p) {
    ctx.save();
    for(let i=0;i<24;i++){
      const a=(i/24)*Math.PI*2,v=80+(i%4)*35,x=CX+Math.cos(a)*v*p,y=168+Math.sin(a)*v*p+115*p*p;
      ctx.save();ctx.translate(x,y);ctx.rotate(p*6+i);ctx.globalAlpha=1-clamp((p-.6)/.4);ctx.fillStyle=theme.confetti[i%theme.confetti.length];ctx.fillRect(-2,-5,4,10);ctx.restore();
    }
    ctx.restore();
  }
  function render(ctx, scene, t = 0, prize = '$1 余额', won = true) {
    ctx.clearRect(0,0,W,H);ctx.save();
    glow(ctx,210,300,190,theme.ambient);glow(ctx,210,443,150,theme.groundGlow);
    ellipse(ctx,210,443,165,20,theme.groundShadow);drawLever(ctx,t);drawGlobe(ctx,scene,t);drawCase(ctx,t);drawDispensed(ctx,t);drawReveal(ctx,t,prize,won);ctx.restore();
  }
  return {width:W,height:H,makeScene,step,render,clamp,setTheme};
}
