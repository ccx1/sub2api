const TAU = Math.PI * 2;

function makeMesh(THREE, parent, options) {
  const mesh = new THREE.Mesh(options.geometry, options.material);
  mesh.castShadow = options.shadow !== false;
  mesh.receiveShadow = options.shadow !== false;
  if (options.position) mesh.position.set(...options.position);
  if (options.rotation) mesh.rotation.set(...options.rotation);
  parent.add(mesh);
  return mesh;
}

function lathe(THREE, profile) {
  return new THREE.LatheGeometry(profile.map(([r, y]) => new THREE.Vector2(r, y)), 96);
}

function ring(THREE, parent, spec) {
  return makeMesh(THREE, parent, {
    geometry: new THREE.TorusGeometry(spec.radius, spec.tube || .018, 12, 96),
    material: spec.material,
    position: [0, spec.y, 0],
    rotation: [Math.PI / 2, 0, 0]
  });
}

function arch(THREE, spec, hole = false) {
  const shape = hole ? new THREE.Path() : new THREE.Shape();
  const x = spec.width / 2, bottom = spec.bottom, shoulder = bottom + spec.height - x;
  shape.moveTo(-x, bottom);
  if (hole) {
    shape.lineTo(-x, shoulder);
    shape.absarc(0, shoulder, x, Math.PI, 0, true);
    shape.lineTo(x, bottom);
  } else {
    shape.lineTo(x, bottom);
    shape.lineTo(x, shoulder);
    shape.absarc(0, shoulder, x, 0, Math.PI, false);
  }
  shape.closePath();
  return shape;
}

function archFrame(THREE, spec) {
  const shape = arch(THREE, spec);
  shape.holes.push(arch(THREE, {
    width: spec.width - 2 * spec.lip,
    height: spec.height - 2 * spec.lip,
    bottom: spec.bottom + spec.lip
  }, true));
  return shape;
}

function bodyGeometry(THREE) {
  const profile = [[0,.15],[.94,.15],[1.055,.18],[1.115,.23],[1.13,.31],
    [1.12,.93],[1.08,1.18],[1,1.27],[.89,1.30],[0,1.30]];
  const dense = [];
  for (let i = 0; i < profile.length - 1; i++) {
    const [r0,y0] = profile[i], [r1,y1] = profile[i + 1];
    const divisions = Math.max(1, Math.ceil(Math.abs(y1 - y0) / .023));
    for (let j = 0; j < divisions; j++) dense.push([r0 + (r1-r0)*j/divisions, y0 + (y1-y0)*j/divisions]);
  }
  dense.push(profile.at(-1));
  const geometry = lathe(THREE, dense), positions = geometry.attributes.position;
  const indices = geometry.index.array, kept = [];
  // 去掉机身正面的真实洞口；厚边框遮住切口，内部另有后壁和侧壁。
  for (let i = 0; i < indices.length; i += 3) {
    const a=indices[i], b=indices[i+1], c=indices[i+2];
    const x=(positions.getX(a)+positions.getX(b)+positions.getX(c))/3;
    const y=(positions.getY(a)+positions.getY(b)+positions.getY(c))/3;
    const z=(positions.getZ(a)+positions.getZ(b)+positions.getZ(c))/3;
    const inside = y > .30 && (y <= .60 ? Math.abs(x) < .31 : x*x + (y-.60)**2 < .31**2);
    if (!(z > .7 && inside)) kept.push(a,b,c);
  }
  geometry.setIndex(kept);
  return geometry;
}

function makeMaterials(THREE) {
  const physical = options => new THREE.MeshPhysicalMaterial(options);
  return {
    body: physical({color:'#243d4c',metalness:.78,roughness:.27,clearcoat:.48,clearcoatRoughness:.18}),
    trim: physical({color:'#b8d4df',metalness:.94,roughness:.19,clearcoat:.5}),
    cavity: physical({color:'#07111a',metalness:.12,roughness:.74}),
    rubber: physical({color:'#071015',metalness:0,roughness:.85}),
    cyan: physical({color:'#89f6ff',emissive:'#38bacd',emissiveIntensity:.45,metalness:.35,roughness:.17,clearcoat:1}),
    mint: physical({color:'#52e2b7',emissive:'#159d7b',emissiveIntensity:.3,metalness:.3,roughness:.18,clearcoat:1}),
    glass: physical({color:'#effdff',metalness:0,roughness:.025,transmission:.97,thickness:.05,ior:1.46,clearcoat:1,clearcoatRoughness:.025,attenuationColor:'#c9f3fa',attenuationDistance:5,envMapIntensity:1.25,depthWrite:false}),
    capsuleTop: physical({color:'#e8faff',metalness:0,roughness:.09,transmission:.56,thickness:.024,ior:1.46,clearcoat:1,clearcoatRoughness:.05,envMapIntensity:1.2,side:THREE.DoubleSide}),
    capsuleCyan: physical({color:'#20a9c5',metalness:.22,roughness:.2,clearcoat:1,clearcoatRoughness:.08}),
    capsuleMint: physical({color:'#39be98',metalness:.2,roughness:.2,clearcoat:1,clearcoatRoughness:.08}),
    capsulePearl: physical({color:'#dceef8',metalness:.35,roughness:.19,clearcoat:1,clearcoatRoughness:.08}),
    capsuleSlate: physical({color:'#69899d',metalness:.55,roughness:.21,clearcoat:1,clearcoatRoughness:.08}),
    capsuleGold: physical({color:'#d9a948',metalness:.82,roughness:.2,clearcoat:1,clearcoatRoughness:.1}),
    capsuleInsert: physical({color:'#f1fbff',metalness:.15,roughness:.45})
  };
}

function buildBody(THREE, group, m) {
  makeMesh(THREE, group, {geometry:bodyGeometry(THREE),material:m.body});
  makeMesh(THREE, group, {geometry:lathe(THREE,[[0,.055],[1.20,.055],[1.30,.09],[1.35,.15],[1.35,.20],[1.30,.25],[0,.25]]),material:m.trim});
  ring(THREE,group,{radius:1.325,tube:.018,y:.22,material:m.cyan});
  ring(THREE,group,{radius:1.115,tube:.016,y:.30,material:m.trim});
  makeMesh(THREE,group,{geometry:lathe(THREE,[[0,1.285],[.70,1.285],[.77,1.32],[.76,1.38],[.64,1.43],[0,1.43]]),material:m.trim});
  ring(THREE,group,{radius:.72,tube:.022,y:1.385,material:m.cyan});
  const extrusion={steps:1,depth:.075,bevelEnabled:true,bevelSegments:3,bevelSize:.014,bevelThickness:.018,curveSegments:24};
  makeMesh(THREE,group,{geometry:new THREE.ExtrudeGeometry(archFrame(THREE,{width:.80,height:.76,bottom:.24,lip:.09}),extrusion),material:m.trim,position:[0,0,1.055]});
  makeMesh(THREE,group,{geometry:new THREE.ExtrudeGeometry(archFrame(THREE,{width:.66,height:.64,bottom:.28,lip:.018}),{depth:.25,bevelEnabled:false,curveSegments:24}),material:m.cavity,position:[0,0,.81]});
  makeMesh(THREE,group,{geometry:new THREE.ExtrudeGeometry(arch(THREE,{width:.62,height:.61,bottom:.30}),{depth:.018,bevelEnabled:false,curveSegments:24}),material:m.cavity,position:[0,0,.80]});
  makeMesh(THREE,group,{geometry:new THREE.BoxGeometry(.58,.04,.35),material:m.cavity,position:[0,.32,1.015]});
  makeMesh(THREE,group,{geometry:new THREE.BoxGeometry(.64,.045,.055),material:m.trim,position:[0,.32,1.19]});
  for (const x of [-.89,-.71,-.53,.53,.71,.89]) {
    const z=Math.sqrt(1.12**2-x*x)+.025;
    makeMesh(THREE,group,{geometry:new THREE.SphereGeometry(.041,20,12),material:x<0?m.cyan:m.mint,position:[x,.44,z]});
  }
  const slot = new THREE.Group();slot.position.set(.69,.85,.92);slot.rotation.y=.60;group.add(slot);
  const bezel=makeMesh(THREE,slot,{geometry:new THREE.SphereGeometry(1,24,16),material:m.trim});bezel.scale.set(.135,.185,.035);
  makeMesh(THREE,slot,{geometry:new THREE.BoxGeometry(.028,.18,.018),material:m.cavity,position:[0,0,.038]});
  for (let i=0;i<3;i++) {
    const a=i*TAU/3+.4;
    makeMesh(THREE,group,{geometry:new THREE.CylinderGeometry(.13,.145,.07,24),material:m.rubber,position:[Math.cos(a)*.89,.035,Math.sin(a)*.89]});
  }
}

function buildGlobe(THREE, group, m) {
  const glass=makeMesh(THREE,group,{geometry:new THREE.SphereGeometry(1.23,72,48),material:m.glass,position:[0,2.4,0],shadow:false});
  glass.name='OpticalGlassShell';glass.renderOrder=3;
  ring(THREE,group,{radius:.635,tube:.022,y:3.455,material:m.trim});
  makeMesh(THREE,group,{geometry:lathe(THREE,[[0,3.475],[.55,3.475],[.67,3.51],[.68,3.56],[.59,3.64],[.39,3.72],[.17,3.76],[0,3.76]]),material:m.body});
  ring(THREE,group,{radius:.663,tube:.017,y:3.53,material:m.trim});
  makeMesh(THREE,group,{geometry:new THREE.CylinderGeometry(.135,.16,.10,40),material:m.trim,position:[0,3.80,0]});
  makeMesh(THREE,group,{geometry:new THREE.SphereGeometry(.136,32,16,0,TAU,0,Math.PI/2),material:m.cyan,position:[0,3.85,0]});
  return glass;
}

function buildLever(THREE, group, m) {
  const lever=new THREE.Group();lever.name='LeverPivot';lever.position.set(1.2,.8,.08);group.add(lever);
  makeMesh(THREE,lever,{geometry:new THREE.CylinderGeometry(.15,.15,.27,40),material:m.trim,rotation:[0,0,Math.PI/2]});
  makeMesh(THREE,lever,{geometry:new THREE.CylinderGeometry(.09,.09,.285,32),material:m.body,rotation:[0,0,Math.PI/2]});
  const a=new THREE.Vector3(.11,0,.035),b=new THREE.Vector3(.22,.74,.035);
  const arm=makeMesh(THREE,lever,{geometry:new THREE.CylinderGeometry(.037,.045,a.distanceTo(b),24),material:m.trim});
  arm.position.copy(a).add(b).multiplyScalar(.5);arm.quaternion.setFromUnitVectors(new THREE.Vector3(0,1,0),b.clone().sub(a).normalize());
  makeMesh(THREE,lever,{geometry:new THREE.CylinderGeometry(.074,.074,.08,28),material:m.body,position:[.22,.72,.035]});
  makeMesh(THREE,lever,{geometry:new THREE.SphereGeometry(.165,40,24),material:m.cyan,position:[.22,.88,.035]});
  return lever;
}

function capsule(THREE, materials, spec) {
  const group=new THREE.Group(),upperShell=new THREE.Group(),lowerShell=new THREE.Group();
  const radius=spec.radius,variants=[materials.capsuleCyan,materials.capsuleMint,materials.capsulePearl,materials.capsuleSlate];
  const colored=spec.gold?materials.capsuleGold:variants[spec.index%variants.length];
  group.add(upperShell,lowerShell);upperShell.name='UpperCapsuleShell';lowerShell.name='LowerCapsuleShell';
  makeMesh(THREE,upperShell,{geometry:new THREE.SphereGeometry(radius,32,20,0,TAU,0,Math.PI/2),material:materials.capsuleTop});
  makeMesh(THREE,lowerShell,{geometry:new THREE.SphereGeometry(radius,32,20,0,TAU,Math.PI/2,Math.PI/2),material:colored});
  ring(THREE,upperShell,{radius:radius*.985,tube:.006,y:.006,material:materials.trim});
  ring(THREE,lowerShell,{radius:radius,tube:.007,y:-.004,material:colored});
  makeMesh(THREE,lowerShell,{geometry:new THREE.CircleGeometry(radius*.96,32),material:colored,rotation:[-Math.PI/2,0,0],position:[0,-.004,0]});
  makeMesh(THREE,lowerShell,{geometry:new THREE.BoxGeometry(radius*.65,radius*.4,radius*.2),material:materials.capsuleInsert,position:[0,radius*.12,0],rotation:[0,.4,.12]});
  group.userData={radius,index:spec.index,gold:spec.gold,upperShell,lowerShell};
  return {group,upperShell,lowerShell};
}

function seededRandom(seed) {
  return () => {
    seed=(seed+0x6D2B79F5)|0;
    let n=Math.imul(seed^(seed>>>15),1|seed);
    n^=n+Math.imul(n^(n>>>7),61|n);
    return ((n^(n>>>14))>>>0)/4294967296;
  };
}

function resolveCapsuleContacts(capsules) {
  for (let i=0;i<capsules.length;i++) for (let j=i+1;j<capsules.length;j++) {
    const a=capsules[i],b=capsules[j],p=a.position,q=b.position;
    const dx=q.x-p.x,dy=q.y-p.y,dz=q.z-p.z,d=Math.hypot(dx,dy,dz);
    const diameter=a.userData.radius+b.userData.radius;
    if (d>=diameter||d<1e-8) continue;
    const correction=(diameter-d)*.5/d;
    p.x-=dx*correction;p.y-=dy*correction;p.z-=dz*correction;
    q.x+=dx*correction;q.y+=dy*correction;q.z+=dz*correction;
  }
  for (const ball of capsules) {
    const p=ball.position,dy=p.y-2.4,d=Math.hypot(p.x,dy,p.z);
    const limit=1.23-ball.userData.radius-.008;
    if (d<=limit) continue;
    const scale=limit/d;
    p.x*=scale;p.y=2.4+dy*scale;p.z*=scale;
  }
}

function settleCapsules(capsules) {
  const dt=1/120,velocities=capsules.map(()=>({x:0,y:0,z:0}));
  for (let frame=0;frame<480;frame++) {
    const previous=capsules.map(({position:p})=>({x:p.x,y:p.y,z:p.z}));
    capsules.forEach((ball,i)=>{
      const p=ball.position,v=velocities[i];
      v.x*=.994;v.y=(v.y-9.8*dt)*.994;v.z*=.994;
      p.x+=v.x*dt;p.y+=v.y*dt;p.z+=v.z*dt;
    });
    for (let pass=0;pass<10;pass++) resolveCapsuleContacts(capsules);
    capsules.forEach(({position:p},i)=>{
      const v=velocities[i],prev=previous[i];
      v.x=(p.x-prev.x)/dt*.965;v.y=(p.y-prev.y)/dt*.965;v.z=(p.z-prev.z)/dt*.965;
    });
  }
  // 清除沉降末尾残余接触误差，静止与重抽共用同一组沉底位置。
  for (let pass=0;pass<160;pass++) resolveCapsuleContacts(capsules);
  capsules.forEach(ball=>{ball.userData.home=ball.position.clone();});
}

function buildCapsules(THREE, group, materials) {
  const random=seededRandom(0x1c0de17),centers=[],capsules=[];
  for (let attempt=0;centers.length<24&&attempt<20000;attempt++) {
    const point=new THREE.Vector3((random()-.5)*1.94,-.87+random()*1.28,(random()-.5)*1.94);
    if (point.length()>.98||centers.some(p=>p.distanceToSquared(point)<.409**2)) continue;
    centers.push(point);
  }
  if (centers.length!==24) throw new Error('Unable to pack the deterministic capsule layout');
  centers.forEach((point,index)=>{
    const ball=capsule(THREE,materials,{radius:.20,index,gold:index===5||index===17}).group;
    ball.name='Capsule-'+String(index+1).padStart(2,'0');
    ball.position.copy(point).add(new THREE.Vector3(0,2.4,0));
    ball.rotation.set(random()*TAU,random()*TAU,random()*TAU);
    ball.userData.initialRotation=ball.rotation.clone();
    group.add(ball);capsules.push(ball);
  });
  settleCapsules(capsules);
  return capsules;
}

export function createGachaModel(THREE, scene) {
  const group=new THREE.Group(),materials=makeMaterials(THREE);
  group.name='LuckyGachaModel';scene.add(group);
  buildBody(THREE,group,materials);
  const glass=buildGlobe(THREE,group,materials),lever=buildLever(THREE,group,materials);
  const capsules=buildCapsules(THREE,group,materials);
  const prize=capsule(THREE,materials,{radius:.265,index:0,gold:true});
  const dispensed=prize.group,upperShell=prize.upperShell,lowerShell=prize.lowerShell;
  dispensed.name='DispensedPrize';dispensed.visible=false;dispensed.position.set(0,.49,1.27);group.add(dispensed);
  function setTheme(mode) {
    const light=mode==='light';
    materials.body.color.set(light?'#d3e4ed':'#243d4c');
    materials.body.roughness=light?.23:.27;
    materials.trim.color.set(light?'#dceef8':'#b8d4df');
    materials.cyan.color.set(light?'#0ea5e9':'#89f6ff');
    materials.cyan.emissive.set(light?'#147b98':'#38bacd');
    materials.cyan.emissiveIntensity=light?.2:.45;
    materials.mint.color.set(light?'#10b981':'#52e2b7');
    materials.mint.emissiveIntensity=light?.12:.3;
    materials.glass.attenuationColor.set(light?'#ddf6ff':'#c9f3fa');
    return light?'light':'dark';
  }
  setTheme('dark');
  return {group,capsules,glass,lever,dispensed,upperShell,lowerShell,materials,setTheme};
}
