package skin

const common = `package main

var Base vec3
var Ink vec3
var Dark float
var Intensity float
var Seed float
var PatternScale float
var Time float

func hash(p vec2) float {
	q := fract(vec3(p.x, p.y, p.x) * vec3(0.1031, 0.1030, 0.0973))
	q += dot(q, q.yzx + 33.33)
	return fract((q.x + q.y) * q.z)
}

func noise(p vec2) float {
	i := floor(p)
	f := fract(p)
	u := f*f*(3 - 2*f)
	a := mix(hash(i), hash(i+vec2(1, 0)), u.x)
	b := mix(hash(i+vec2(0, 1)), hash(i+vec2(1, 1)), u.x)
	return mix(a, b, u.y)
}

func origin(pos vec2) vec2 {
	return pos*max(1.0, PatternScale) + Seed*vec2(37.21, 53.47)
}

func phase() float {
	return Time * 0.05235987756
}

// Preserve the base color's readability, including light-theme notes with
// a dark base. Bound luminance and tint by bounding every output channel.
func surface(tone float, tint vec3) vec4 {
	direction := sign(dot(Ink-Base, vec3(0.2126, 0.7152, 0.0722)))
	tone = clamp(tone, -1, 1)
	lift := direction * (max(tone, 0.0)*mix(0.075, 0.085, Dark) + min(tone, 0.0)*0.025)
	chroma := clamp(tint, vec3(-1), vec3(1)) * mix(0.022, 0.029, Dark)
	delta := clamp(vec3(lift)+chroma, vec3(-0.095), vec3(0.095))
	return vec4(clamp(Base + Intensity*delta, vec3(0), vec3(1)), 1)
}
`

const paper = `
func Fragment(dst vec4, pos vec2) vec4 {
	p := origin(pos)
	warp := noise(p / 38)
	fiber := noise(vec2((p.x + p.y*0.27)*1.7, p.y*0.11))
	tooth := hash(floor(p*1.4))
	weight := 0.68*smoothstep(0.52, 0.98, fiber) + 0.29*warp + 0.13*tooth
	return surface(weight, vec3(0.22, 0.05, -0.30)*weight)
}
`

const grain = `
func Fragment(dst vec4, pos vec2) vec4 {
	p := origin(pos)
	grain := hash(floor(p*1.6)) + hash(floor(p*0.74) + 9)
	return surface(grain*0.63-0.27, vec3(0))
}
`

const dots = `
func Fragment(dst vec4, pos vec2) vec4 {
	p := origin(pos)
	center := (floor(p/12) + 0.5) * 12
	weight := 1 - smoothstep(0.46, 1.18, distance(p, center))
	return surface(weight*0.79, vec3(0))
}
`

const softLight = `
func Fragment(dst vec4, pos vec2) vec4 {
	uv := pos / max(rectSize(), vec2(1))
	shift := fract(Seed*0.381)*0.22
	a := 1 - smoothstep(0.05, 1.03, length((uv - vec2(0.18+shift, 0.14))*vec2(1, 1.2)))
	b := 1 - smoothstep(0.09, 0.92, distance(uv, vec2(0.94, 0.86-shift)))
	return surface(0.78*a + 0.54*b, vec3(0.58, 0.23, -0.55)*a + vec3(-0.67, -0.08, 0.73)*b)
}
`

const aurora = `
func Fragment(dst vec4, pos vec2) vec4 {
	uv := pos / max(rectSize(), vec2(1))
	t := phase() + Seed*0.017
	bend := 0.46 + 0.16*sin(5*uv.x + t) + 0.06*cos(11*uv.x-2*t)
	fold := uv.y - bend
	a := 1 - smoothstep(0.04, 0.29, abs(fold))
	b := 1 - smoothstep(0.025, 0.20, abs(fold + 0.19 + 0.05*sin(7*uv.x+t)))
	return surface(0.64*a+0.27*b, vec3(-0.82, 0.76, 0.53)*a + vec3(0.43, -0.43, 0.88)*b)
}
`

const fluid = `
func Fragment(dst vec4, pos vec2) vec4 {
	p := origin(pos) / 135
	t := phase()
	drift := 1.15*vec2(sin(t), cos(t))
	warp := vec2(noise(p+drift), noise(p*0.83-drift+7))
	field := noise(p + 2.1*warp + drift*0.38)
	weight := smoothstep(0.17, 0.88, field)
	return surface(0.82*weight, mix(vec3(0.57, -0.28, 0.66), vec3(-0.56, 0.42, 0.68), warp.x)*weight)
}
`

const lights = `
func Fragment(dst vec4, pos vec2) vec4 {
	p := origin(pos)
	cell := floor(p/29)
	jitter := vec2(hash(cell+1), hash(cell+2))
	center := (cell + 0.22 + 0.56*jitter) * 29
	t := phase()
	n := hash(cell)
	breath := 0.5 + 0.5*sin(3*t + n*19)
	r := distance(p, center)
	weight := smoothstep(0.55, 0.9, n) * (0.30+0.70*breath)
	dot := 1 - smoothstep(0.62, 1.5+0.5*breath, r)
	halo := 1 - smoothstep(0.1, 7.2, r)
	return surface(weight*(0.78*dot+0.20*halo), vec3(-0.42, 0.34, 0.85)*weight*halo)
}
`

const caustics = `
func Fragment(dst vec4, pos vec2) vec4 {
	p := origin(pos) / 44
	t := phase()
	x := p.x + 0.48*sin(p.y*1.45+t) + 0.35*cos(p.x*0.81-t)
	y := p.y + 0.54*cos(p.x*1.13-t) + 0.27*sin(p.y*0.93+t)
	a := sin(x+y) + sin(x-y) + 0.69*cos(y*1.9)
	b := sin(y-0.78*x+t) + cos(x*1.7+y) + 0.74*sin(y*1.9-x)
	net := 1 - smoothstep(0.10, 0.62, min(abs(a), abs(b)))
	cast := smoothstep(0.16, 0.9, noise(p*0.42 + vec2(cos(t), sin(t))))
	return surface(0.68*net*cast + 0.28*cast, vec3(-0.62, 0.33, 0.55)*cast)
}
`
