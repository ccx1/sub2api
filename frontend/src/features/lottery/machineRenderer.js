import { createGachaModel } from './machineModel.js'

export function createMachineRenderer(host, onStatus, loader = () => import('./vendor/three.module.js')) {
  let THREE, renderer, world, camera, model, environment, observer, lights
  let disposed = false, mode = 'loading', time = 0, theme = 'dark', simTime = 0, bodies = []
  let drag = null, yaw = .32, pitch = .08
  const cleanups = []
  const ease = value => 1 - (1 - Math.max(0, Math.min(1, value))) ** 3
  const listen = (target, event, callback) => {
    target.addEventListener(event, callback)
    cleanups.push(() => target.removeEventListener(event, callback))
  }
  function release() {
    observer?.disconnect()
    while (cleanups.length) cleanups.pop()()
    const geometries = new Set(), materials = new Set(), textures = new Set()
    world?.traverse(object => {
      object.shadow?.dispose?.()
      if (object.geometry) geometries.add(object.geometry)
      if (object.material) (Array.isArray(object.material) ? object.material : [object.material]).forEach(material => materials.add(material))
    })
    materials.forEach(material => {
      Object.values(material).forEach(value => { if (value?.isTexture) textures.add(value) })
      material.dispose()
    })
    geometries.forEach(geometry => geometry.dispose()); textures.forEach(texture => texture.dispose())
    environment?.dispose(); environment = null
    if (renderer) { renderer.domElement.remove(); renderer.dispose(); renderer.forceContextLoss?.(); renderer = null }
    model = null; world = null; camera = null
  }
  function fail() {
    if (disposed) return
    release(); mode = 'fallback'; onStatus(mode)
  }
  function repaint() {
    if (mode !== 'ready' || disposed) return
    try { renderer.render(world, camera) } catch { fail() }
  }
  function cameraPose() {
    camera.position.set(Math.sin(yaw) * 7.6, 2.55 + pitch * 4, Math.cos(yaw) * 7.6)
    camera.lookAt(0, 1.95, 0)
  }
  function size() {
    if (!renderer || !camera) return
    const width = Math.max(220, host.clientWidth || 320)
    renderer.setSize(width, width * 530 / 420, false)
    camera.aspect = 420 / 530; camera.updateProjectionMatrix(); repaint()
  }
  function reset() {
    simTime = 0
    if (!model) return
    bodies = model.capsules.map(capsule => {
      capsule.position.copy(capsule.userData.home)
      capsule.rotation.copy(capsule.userData.initialRotation)
      return { mesh: capsule, v: new THREE.Vector3(), r: capsule.userData.radius }
    })
    model.dispensed.visible = false
    model.upperShell.position.set(0, 0, 0); model.upperShell.rotation.set(0, 0, 0)
  }
  function physics(dt, mixing, now) {
    for (const [i, body] of bodies.entries()) {
      const p = body.mesh.position; body.v.y -= 7.5 * dt
      if (mixing) {
        body.v.x += (-(p.y - 2.4) * 21 + Math.sin(now * 8 + i) * 3.1) * dt
        body.v.y += (p.x * 21 + Math.cos(now * 6 + i * 1.6) * 3.5 + 6) * dt
        body.v.z += (Math.cos(now * 5 + i * 2.3) * 4 - p.z * 1.8) * dt
        if (body.v.length() > 4.6) body.v.setLength(4.6)
      }
      body.v.multiplyScalar(mixing ? .999 : .988); p.addScaledVector(body.v, dt)
      body.mesh.rotation.x += body.v.z * dt * 2; body.mesh.rotation.z -= body.v.x * dt * 2
    }
    resolveCollisions()
  }
  function resolveCollisions() {
    const normal = new THREE.Vector3(), relative = new THREE.Vector3()
    for (let pass = 0; pass < 3; pass++) {
      for (let i = 0; i < bodies.length; i++) for (let j = i + 1; j < bodies.length; j++) {
        const a = bodies[i], b = bodies[j]; normal.subVectors(b.mesh.position, a.mesh.position)
        const distance = normal.length(), minimum = a.r + b.r
        if (distance >= minimum || distance < .00001) continue
        normal.divideScalar(distance); const shift = (minimum - distance) * .505
        a.mesh.position.addScaledVector(normal, -shift); b.mesh.position.addScaledVector(normal, shift)
        const impact = relative.subVectors(b.v, a.v).dot(normal)
        if (impact < 0) { a.v.addScaledVector(normal, impact * .84); b.v.addScaledVector(normal, -impact * .84) }
      }
      for (const body of bodies) {
        normal.copy(body.mesh.position); normal.y -= 2.4
        const distance = normal.length(), radius = 1.23 - body.r - .025
        if (distance <= radius) continue
        normal.divideScalar(distance); body.mesh.position.copy(normal).multiplyScalar(radius); body.mesh.position.y += 2.4
        const outward = body.v.dot(normal); if (outward > 0) body.v.addScaledVector(normal, -1.65 * outward)
      }
    }
  }
  function updateMotion(now) {
    if (now < simTime) reset()
    while (simTime < Math.min(now, 5.3) - .0001) {
      const dt = Math.min(1 / 120, Math.min(now, 5.3) - simTime)
      physics(dt, simTime > .4 && simTime < 2.55, simTime); simTime += dt
    }
    model.lever.rotation.z = -ease(now / .5) * (now > 2.55 ? 1 - ease((now - 2.55) / .5) : 1) * 1.1
    model.dispensed.visible = now >= 2.55
    if (!model.dispensed.visible) return
    const p = Math.max(0, Math.min(1, (now - 2.55) / .75))
    const bounce = p < .6 ? .25 * ease(p / .6) : .25 - Math.sin((p - .6) / .4 * Math.PI) * .11
    model.dispensed.position.set(.3 * ease(p), .54 - bounce, 1.02 + 1.02 * ease(p))
    model.dispensed.rotation.set((1 - p) * Math.sin(p * Math.PI) * 2, 0, (1 - p) * Math.sin(p * Math.PI * 2) * .5)
    const opening = ease((now - 3.3) / .55)
    model.upperShell.position.set(-.18 * opening, .52 * opening, 0); model.upperShell.rotation.z = opening * .62
  }
  function setTheme(value) {
    theme = value === 'light' ? 'light' : 'dark'
    if (!model) return
    model.setTheme(theme); renderer.toneMappingExposure = theme === 'dark' ? 1.05 : 1.18
    world.environmentIntensity = theme === 'dark' ? .85 : 1.1
    lights.ambient.intensity = theme === 'dark' ? 1 : 1.5
    lights.floor.material.opacity = theme === 'dark' ? .3 : .18; repaint()
  }
  function environmentMap() {
    const room = new THREE.Scene(); room.background = new THREE.Color('#526976')
    const panels = [[-4, 3, 1, Math.PI / 2, 1.1, 6], [4, 3, 0, -Math.PI / 2, .65, 5]]
    panels.forEach(([x, y, z, rotation, width, height]) => {
      const panel = new THREE.Mesh(new THREE.PlaneGeometry(width, height), new THREE.MeshBasicMaterial({ color: '#ffffff', side: THREE.DoubleSide }))
      panel.material.color.multiplyScalar(4); panel.position.set(x, y, z); panel.rotation.y = rotation; room.add(panel)
    })
    const generator = new THREE.PMREMGenerator(renderer)
    try { environment = generator.fromScene(room, .03); world.environment = environment.texture }
    finally { generator.dispose(); room.traverse(object => { object.geometry?.dispose(); object.material?.dispose() }) }
  }
  function lighting() {
    const ambient = new THREE.HemisphereLight('#d7f7ff', '#0b1620', 1.2); world.add(ambient)
    const key = new THREE.DirectionalLight('#ffffff', 4); key.position.set(-3, 6, 5); key.castShadow = true; world.add(key)
    key.shadow.mapSize.set(1024, 1024); key.shadow.camera.left = -3; key.shadow.camera.right = 3
    key.shadow.camera.top = 5; key.shadow.camera.bottom = -1; key.shadow.normalBias = .02; key.shadow.bias = -.0004
    const rim = new THREE.DirectionalLight('#7be8f8', 2.4); rim.position.set(4, 3, -3); world.add(rim)
    const floor = new THREE.Mesh(new THREE.CircleGeometry(4, 64), new THREE.ShadowMaterial({ opacity: .28 }))
    floor.rotation.x = -Math.PI / 2; floor.position.y = .005; floor.receiveShadow = true; world.add(floor)
    lights = { ambient, key, rim, floor }
  }
  function interactions() {
    const canvas = renderer.domElement
    listen(canvas, 'pointerdown', event => { if (event.button === 0) { drag = { x: event.clientX, y: event.clientY }; canvas.setPointerCapture?.(event.pointerId) } })
    listen(canvas, 'pointermove', event => {
      if (!drag) return
      yaw = Math.max(-.75, Math.min(.75, yaw + (event.clientX - drag.x) * .007))
      pitch = Math.max(-.1, Math.min(.4, pitch + (event.clientY - drag.y) * .003))
      drag = { x: event.clientX, y: event.clientY }; cameraPose(); repaint()
    })
    listen(canvas, 'pointerup', () => { drag = null }); listen(canvas, 'pointercancel', () => { drag = null })
    listen(canvas, 'webglcontextlost', event => { event.preventDefault(); fail() })
    if (window.ResizeObserver) { observer = new ResizeObserver(size); observer.observe(host) }
    else listen(window, 'resize', size)
  }
  const timeout = window.setTimeout(() => { if (mode === 'loading') fail() }, 15000)
  async function initialize() {
    try {
      THREE = await loader()
      if (disposed || mode !== 'loading') return
      world = new THREE.Scene(); camera = new THREE.PerspectiveCamera(37, 420 / 530, .1, 50); cameraPose()
      renderer = new THREE.WebGLRenderer({ alpha: true, antialias: true, powerPreference: 'high-performance' })
      renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2)); renderer.outputColorSpace = THREE.SRGBColorSpace
      renderer.toneMapping = THREE.ACESFilmicToneMapping; renderer.shadowMap.enabled = true
      renderer.shadowMap.type = THREE.PCFSoftShadowMap; renderer.setClearColor('#000000', 0)
      renderer.domElement.className = 'lottery-webgl'; renderer.domElement.setAttribute('aria-hidden', 'true')
      environmentMap(); lighting(); model = createGachaModel(THREE, world); reset(); size(); setTheme(theme); updateMotion(time)
      renderer.render(world, camera); host.appendChild(renderer.domElement); interactions()
      clearTimeout(timeout); mode = 'ready'; onStatus(mode); repaint()
    } catch { clearTimeout(timeout); fail() }
  }
  onStatus(mode); void initialize()
  return {
    snapshot(now, value) { time = now; setTheme(value); if (mode === 'ready' && !disposed) { updateMotion(now); repaint() } },
    reset,
    dispose() { if (disposed) return; disposed = true; clearTimeout(timeout); release() }
  }
}
