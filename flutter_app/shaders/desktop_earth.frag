#version 460 core
#include <flutter/runtime_effect.glsl>

uniform float uRadius;
uniform float uLongitude;
uniform float uError;
uniform float uLight;
uniform float uGrayscale;
uniform sampler2D uAtlas;

out vec4 fragColor;

const float pi = 3.14159265359;

void main() {
  vec2 point = FlutterFragCoord().xy / uRadius;
  float radiusSquared = dot(point, point);
  if (radiusSquared > 1.015) {
    fragColor = vec4(0.0);
  } else {
    float depth = sqrt(max(0.0, 1.0 - radiusSquared));
    // Project the visible hemisphere onto the bundled equirectangular surface.
    // Tilt the rotation axis and pitch the equator slightly below centre.
    vec2 upright = mat2(0.978, -0.208, 0.208, 0.978) * vec2(point.x, -point.y);
    vec3 normal = vec3(
      upright.x,
      upright.y * 0.956 + depth * 0.292,
      depth * 0.956 - upright.y * 0.292
    );
    vec2 uv = vec2(
      fract(0.5 + atan(normal.x, normal.z) / (2.0 * pi) + uLongitude),
      0.5 - asin(clamp(normal.y, -1.0, 1.0)) / pi
    );
    vec3 sampleColor = texture(uAtlas, uv).rgb;

    // The atlas uses warm colours for lights and cool colours for terrain.
    float warmth = smoothstep(0.035, 0.31, sampleColor.r - sampleColor.b);
    float emission = warmth * smoothstep(0.18, 0.68, sampleColor.r);
    float limb = pow(1.0 - depth, 4.0);
    float luma = dot(sampleColor, vec3(0.2126, 0.7152, 0.0722));
    float unlit = mix(luma, min(luma, 0.125), emission);
    float gray = (0.035 + unlit * 1.14) * (0.63 + 0.49 * depth) + 0.11 * limb;
    vec3 surface = vec3(gray);
    if (uGrayscale < 1.0) {
      if (uError > 0.5) {
        surface = vec3(0.09, 0.016, 0.045) + gray * vec3(1.65, 0.42, 0.58);
      } else {
        // One rotating illustration throughout takeoff, landing and disconnect.
        vec3 terrain = mix(vec3(luma), sampleColor, 0.37) * (0.64 + 0.68 * depth);
        vec3 city = mix(sampleColor, vec3(1.0, 0.84, 0.55), 0.38);
        if (uLight > 0.0) {
          vec3 normalView = vec3(point.x, -point.y, depth);
          float sun = smoothstep(-0.30, 0.84, dot(normalView, vec3(-0.62, 0.38, 0.69)));
          float relief = mix(luma, min(luma, 0.16), emission);
          vec3 ocean = mix(vec3(0.07, 0.30, 0.66), vec3(0.15, 0.58, 0.77),
                           smoothstep(0.02, 0.16, relief));
          vec3 land = mix(vec3(0.36, 0.50, 0.39), vec3(0.94, 0.70, 0.38),
                          smoothstep(0.15, 0.39, relief));
          vec3 day = mix(ocean, land, smoothstep(0.10, 0.22, relief));
          day = mix(day, vec3(1.0, 0.96, 0.87), smoothstep(0.34, 0.65, relief));
          day *= (0.94 + 0.72 * relief) * vec3(1.10, 1.02, 0.92);
          day = mix(vec3(dot(day, vec3(0.2126, 0.7152, 0.0722))), day, 0.91) * 0.88;
          vec3 dusk = mix(terrain * vec3(0.65, 0.82, 1.16), city, emission);
          vec3 lit = mix(dusk, day, 0.12 + 0.84 * sun) +
                     limb * mix(vec3(0.06, 0.12, 0.22), vec3(0.74, 0.61, 0.42), sun);
          surface = mix(vec3(gray), lit, uLight);
        }
      }
      surface = mix(surface, vec3(gray), uGrayscale);
    }

    float alpha = 1.0 - smoothstep(0.985, 1.006, sqrt(radiusSquared));
    fragColor = vec4(clamp(surface, 0.0, 1.0) * alpha, alpha);
  }
}
