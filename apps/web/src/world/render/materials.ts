import * as THREE from 'three'

// Colors stay in sRGB from the texture to the screen: shading in sRGB looks like the game.

const vertexShader = /* glsl */ `
  in vec4 tex;
  // Centroid: on the edge of a face the texture must not start again from the other side.
  centroid out vec2 vUv;
  flat out float vLayer;
  flat out float vShade;

  void main() {
    vUv = tex.xy / 16.0;
    vLayer = tex.z;
    vShade = tex.w / 255.0;
    gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
  }
`

const fragmentShader = /* glsl */ `
  uniform sampler2DArray blocks;
  centroid in vec2 vUv;
  flat in float vLayer;
  flat in float vShade;
  out vec4 color;

  void main() {
    color = texture(blocks, vec3(vUv, vLayer));
    #ifdef CUTOUT
      if (color.a < 0.5) discard;
      color.a = 1.0;
    #endif
    color.rgb *= vShade;
  }
`

export function createMaterials(blocks: THREE.DataArrayTexture) {
  const common = { glslVersion: THREE.GLSL3, vertexShader, fragmentShader, uniforms: { blocks: { value: blocks } } }
  return {
    solid: new THREE.ShaderMaterial({ ...common, defines: { CUTOUT: '' } }),
    translucent: new THREE.ShaderMaterial({ ...common, transparent: true, depthWrite: false }),
  }
}
