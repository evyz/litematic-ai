import * as THREE from 'three'

// Colors stay in sRGB from the texture to the screen: shading in sRGB looks like the game.

const vertexShader = /* glsl */ `
  in vec4 tex;
  // Centroid: on the edge of a face the texture must not start again from the other side.
  centroid out vec2 vUv;
  flat out float vLayer;
  flat out float vShade;
  out vec2 vFromCamera;

  void main() {
    vUv = tex.xy / 16.0;
    vLayer = tex.z;
    vShade = tex.w / 255.0;
    // Chunks are loaded in whole columns, so height does not matter: a build is clear from high above.
    vFromCamera = (modelMatrix * vec4(position, 1.0)).xz - cameraPosition.xz;
    gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
  }
`

const fragmentShader = /* glsl */ `
  uniform sampler2DArray blocks;
  uniform vec3 fogColor;
  uniform vec2 fogRange; // start and end, an end of 0 means no fog
  centroid in vec2 vUv;
  flat in float vLayer;
  flat in float vShade;
  in vec2 vFromCamera;
  out vec4 color;

  void main() {
    color = texture(blocks, vec3(vUv, vLayer));
    #ifdef CUTOUT
      if (color.a < 0.5) discard;
      color.a = 1.0;
    #endif
    color.rgb *= vShade;
    if (fogRange.y > 0.0) {
      color.rgb = mix(color.rgb, fogColor, smoothstep(fogRange.x, fogRange.y, length(vFromCamera)));
    }
  }
`

/** There is no fog until setFog. */
export function createMaterials(blocks: THREE.DataArrayTexture) {
  const uniforms = {
    blocks: { value: blocks },
    fogColor: { value: new THREE.Vector3() },
    fogRange: { value: new THREE.Vector2() },
  }
  const common = { glslVersion: THREE.GLSL3, vertexShader, fragmentShader, uniforms }
  return {
    solid: new THREE.ShaderMaterial({ ...common, defines: { CUTOUT: '' } }),
    translucent: new THREE.ShaderMaterial({ ...common, transparent: true, depthWrite: false }),
  }
}

export function setFog(materials: ReturnType<typeof createMaterials>, color: THREE.Color, range: [number, number] | null) {
  const { r, g, b } = color.getRGB({ r: 0, g: 0, b: 0 }, THREE.SRGBColorSpace)
  for (const { uniforms } of Object.values(materials)) {
    uniforms.fogColor!.value.set(r, g, b)
    uniforms.fogRange!.value.set(...(range ?? [0, 0]))
  }
}
