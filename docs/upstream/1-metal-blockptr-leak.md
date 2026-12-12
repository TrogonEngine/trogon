Metal: completion callbacks never delete their blockPtrToID entry, so every submit leaks

**Version:** wgpu v0.35.6 (gogpu v0.56.0), macOS on Intel and Apple Silicon (GitHub's `macos-15-intel` and `macos-latest` runners, Apple Paravirtual device).

**What happens.** The Metal backend registers callback blocks for each command buffer and maps each block's address to an ID in `blockPtrToID` (`internal/hal/metal/objc.go`). The three callbacks (completion handler, frame completion, GPU completion tracking) look the entry up and delete their other registry entries, but never the `blockPtrToID` entry itself. Every submit therefore leaves entries behind, and the Go live heap grows linearly for as long as the program renders.

**Measured.** A loop that renders and submits frames as fast as it can for 5 minutes, with the live heap from `runtime.ReadMemStats` after a forced GC:

| Runner | Unpatched, 0 → 5 min | Patched |
|---|---|---|
| macOS x86 | 1.3 → 6.4 MB (about 120,000 objects kept) | 1.0 → 1.7 MB, flat |
| macOS arm | 1.4 → 4.5 MB (about 76,000 objects kept) | 1.4 → 1.6 MB, flat |

Over 30 minutes the x86 run grew about 0.85 MB a minute, in a straight line. The allocation sites at the top of `runtime.MemProfile`'s live objects were the completion-block registrations in `objc.go`.

**Fix.** Delete the entry when the callback fires. With this patch both Macs stay flat:

```diff
--- a/internal/hal/metal/objc.go
+++ b/internal/hal/metal/objc.go
@@ -837,6 +838,7 @@
 				return 0
 			}
 			blockID := val.(uint64)
+			blockPtrToID.Delete(blockPtr)
 
 			hal.Logger().Debug("metal: completion handler fired", "blockID", blockID)
 
@@ -939,6 +941,7 @@
 				return 0
 			}
 			blockID := val.(uint64)
+			blockPtrToID.Delete(blockPtr)
 
 			hal.Logger().Debug("metal: frame completion fired", "blockID", blockID)
 
@@ -1053,6 +1056,7 @@
 				return 0
 			}
 			blockID := val.(uint64)
+			blockPtrToID.Delete(blockPtr)
 
 			hal.Logger().Debug("metal: GPU completion tracking fired", "blockID", blockID)
 
```

Each block fires once, so deleting on fire should be safe; please check that no path fires a block twice.

*This report was prepared with help from an AI coding assistant; the measurements are from real CI runs.*
