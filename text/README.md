# Trogon Text

Translate messages, lay out mixed-direction text and keep the caret on grapheme boundaries.

[Lay out a label](GETTING_STARTED.md#lay-out-a-label) · [Translate messages](GETTING_STARTED.md#translate) · [Fonts](https://trogonengine.github.io/docs/text/fonts/)

## Install

Use Go 1.27 or later. Run this command inside your Go module.

```sh
go get github.com/trogonengine/text@latest
```

## Try it

From the repository root, run the [selection test](layout_test.go). It inserts a Latin player name into an Arabic greeting and checks that the name stays selectable.

```sh
go test -v -run '^TestTranslatedLabelSelection$' .
```

[All modules](https://trogonengine.github.io/docs/modules/) · [Changelog](https://trogonengine.github.io/docs/changelogs/text/)
