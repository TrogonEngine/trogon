# MaterialX on balls

This draws the materials of MaterialX documents, one ball each:

```sh
go run ./examples/materialx -out balls.png
go run ./examples/materialx -out balls.png wood.mtlx fabric.mtlx
```

Without a file it shows [studio.mtlx](studio.mtlx), which needs no images. Its
lacquer, velvet and glass become factors. The inlay becomes textures. The snow
and the heated steel depend on the position, so they stay in the shader.

The program prints what the import drops or simplifies. `-relief` scales a
document's displacement, 0.05 by default, because many libraries write a depth
of one unit. In a project, set `displacement_scale` in the `.mtlx.meta` file.

The [assets guide](https://github.com/TrogonEngine/trogon/blob/main/content/assets/GUIDE.md#materialx-support)
lists the surfaces and nodes that the import knows.
