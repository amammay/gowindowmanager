#!/usr/bin/env python3
"""Evaluate upstream Rectangle's grid landscapeRect/portraitRect formulas.

Usage: gen_grid_golden.py UPSTREAM_CHECKOUT OUTPUT.json

For every OrientationAware calculation in scope, the upstream statements are
evaluated for a set of visible frames in Cocoa (bottom-origin) coordinates and
converted to the Go port's top-origin coordinates. geometry_golden_test.go
compares placeOn with the result.
"""
import json, math, re, sys, os

FRAMES = [  # x, top-origin y, width, height
    (0, 0, 1920, 1055), (-11, 4, 1001, 1000), (0, 25, 1512, 949), (100, 30, 2559, 1409),
    (0, 0, 1000, 1001), (0, 0, 1000, 1000), (0, 0, 1055, 1920), (7, 33, 1409, 2559),
    (0, 0, 1001, 1003), (13, 9, 1366.5, 727.25), (0, 0, 1081, 1997), (0, 0, 899, 1601),
]
BOTTOM = 37.0  # arbitrary Cocoa minY of the frame

SKIP = re.compile(r"Two(Sixths)|Todo|Specified|Almost|Maximize|Display")

def kebab(name):
    return re.sub(r"(?<!^)(?=[A-Z])", "-", name).lower()

def translate(expr):
    expr = expr.strip()
    for a, b in [("visibleFrameOfScreen.origin.x", "V_minX"), ("visibleFrameOfScreen.origin.y", "V_minY"),
                 ("visibleFrameOfScreen.minX", "V_minX"), ("visibleFrameOfScreen.minY", "V_minY"),
                 ("visibleFrameOfScreen.maxX", "(V_minX+V_w)"), ("visibleFrameOfScreen.maxY", "(V_minY+V_h)"),
                 ("visibleFrameOfScreen.width", "V_w"), ("visibleFrameOfScreen.height", "V_h"),
                 ("rect.origin.x", "R_x"), ("rect.origin.y", "R_y"),
                 ("rect.size.width", "R_w"), ("rect.size.height", "R_h"),
                 ("rect.width", "R_w"), ("rect.height", "R_h"), ("floor(", "math.floor(")]:
        expr = expr.replace(a, b)
    return expr

def evaluate(body, frame):
    x, _, w, h = frame
    st = {"R_x": x, "R_y": BOTTOM, "R_w": w, "R_h": h}
    env = {"math": math, "V_minX": x, "V_minY": BOTTOM, "V_w": w, "V_h": h}
    # Statements run in order; a `let` binding is visible to later statements.
    for let, lhs, rhs in re.findall(r"^\s*(?:let (\w+)|rect\.(origin\.x|origin\.y|size\.width|size\.height))\s*=\s*(.+)$", body, re.M):
        env.update(st)
        value = eval(translate(rhs), {"__builtins__": {}}, env)
        if let:
            env[let] = value
            continue
        key = {"origin.x": "R_x", "origin.y": "R_y", "size.width": "R_w", "size.height": "R_h"}[lhs]
        st[key] = value
    return st

def main(upstream, out):
    calc = os.path.join(upstream, "Rectangle", "WindowCalculation")
    result = {}
    for fn in sorted(os.listdir(calc)):
        if not fn.endswith("Calculation.swift") or SKIP.search(fn):
            continue
        src = open(os.path.join(calc, fn)).read()
        for m in re.finditer(r"class (\w+)Calculation\b[^{]*\{", src):
            name = m.group(1)
            if SKIP.search(name):
                continue
            end = src.find("\nclass ", m.end())
            text = src[m.end(): end if end > 0 else len(src)]
            bodies = {}
            for orient in ("landscape", "portrait"):
                b = re.search(r"func %sRect\(_ visibleFrameOfScreen: CGRect\) -> RectResult \{(.*?)\n    \}" % orient, text, re.S)
                if b and "var rect = visibleFrameOfScreen" in b.group(1):
                    bodies[orient] = b.group(1)
            if len(bodies) != 2:
                continue
            rows = []
            for frame in FRAMES:
                x, ty, w, h = frame
                orient = "landscape" if w > h else "portrait"
                r = evaluate(bodies[orient], frame)
                top = ty + h - (r["R_y"] - BOTTOM) - r["R_h"]
                rows.append({"frame": [x, ty, w, h], "rect": [r["R_x"], top, r["R_w"], r["R_h"]]})
            result[kebab(name)] = rows
    # The vertical thirds are not orientation aware: their statements are
    # TopVerticalThirdCalculation.calculateTopThird and its siblings.
    vertical = {
        "top-vertical-third": "rect.size.height = floor(visibleFrameOfScreen.height / 3.0)\nrect.origin.y = visibleFrameOfScreen.minY + visibleFrameOfScreen.height - rect.height",
        "middle-vertical-third": "let thirdHeight = floor(visibleFrameOfScreen.height / 3.0)\nrect.origin.y = visibleFrameOfScreen.minY + thirdHeight\nrect.size.height = visibleFrameOfScreen.height - thirdHeight * 2",
        "bottom-vertical-third": "rect.size.height = floor(visibleFrameOfScreen.height / 3.0)\nrect.origin.y = visibleFrameOfScreen.minY",
        "top-vertical-two-thirds": "rect.size.height = floor(visibleFrameOfScreen.height * 2 / 3.0)\nrect.origin.y = visibleFrameOfScreen.origin.y + visibleFrameOfScreen.height - rect.height",
        "bottom-vertical-two-thirds": "rect.size.height = floor(visibleFrameOfScreen.height * 2 / 3.0)\nrect.origin.y = visibleFrameOfScreen.minY",
    }
    for name, body in vertical.items():
        rows = []
        for frame in FRAMES:
            x, ty, w, h = frame
            r = evaluate(body, frame)
            rows.append({"frame": [x, ty, w, h], "rect": [r["R_x"], ty + h - (r["R_y"] - BOTTOM) - r["R_h"], r["R_w"], r["R_h"]]})
        result[name] = rows
    with open(out, "w") as f:
        json.dump(result, f, indent=0, sort_keys=True)
        f.write("\n")
    print(len(result), "actions")

if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
