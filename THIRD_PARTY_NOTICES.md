# Third-party notices

GoWindowManager is a Go port of [Rectangle](https://github.com/rxhanson/Rectangle),
pinned to upstream commit adbc8a0560367a6c0a56b2e8ae6f39a24740ab14. The port's
behaviour and default shortcuts follow Rectangle, and its license text is
reproduced below. The desktop UI translations (`internal/localize/localizations_gen.go`) are extracted from
Rectangle's `Localizable.xcstrings` by `scripts/gen_localizations.py` and are covered by the
same license. This file ships in the app bundle as `Contents/Resources/THIRD_PARTY_NOTICES.md`, next to GoWindowManager's own MIT license in `Contents/Resources/LICENSE`.

## Rectangle (MIT License)

MIT License

Copyright (c) 2019-2026 Ryan Hanson
Based on the Spectacle app, Copyright (c) 2017 Eric Czarny eczarny@gmail.com

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

## Go runtime and standard library (BSD-style License)

The Go runtime and standard library linked into the binary are Copyright 2009 The
Go Authors and are licensed under a BSD-style license. The full text is at
https://go.dev/LICENSE. The toolchain that built the binary is recorded in its
build information (`go version -m`).

## macOS system frameworks

The binary links Apple's system frameworks (AppKit, QuartzCore, ApplicationServices
and Carbon). They are part of macOS and are not redistributed with this project.
