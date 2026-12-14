module example.com/game

go 1.27

require (
	example.com/eng v1.0.0
	example.com/gpu v1.0.0
)

replace example.com/gpu v1.0.0 => example.com/gpufork v1.0.0
