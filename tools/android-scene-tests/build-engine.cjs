// Compile only the scene renderer API into an offline classic script for WebView.
const {buildSync} = require('esbuild');
const {join} = require('node:path');
const {version} = require('./node_modules/three/package.json');
buildSync({
  stdin: {
    contents: `export {BufferGeometry, Color, DoubleSide, Float32BufferAttribute, LinearFilter,
      MathUtils, Mesh, MeshBasicMaterial, NoToneMapping, OrthographicCamera, PlaneGeometry,
      RepeatWrapping, Scene, ShaderMaterial, SphereGeometry, SRGBColorSpace, Texture,
      WebGLRenderer} from 'three';`,
    resolveDir: __dirname,
  },
  bundle: true, minify: true, format: 'iife', globalName: 'THREE', legalComments: 'inline',
  outfile: join(__dirname, '../../flutter_app/assets/android_home/vendor', `three-${version}.min.js`),
});
