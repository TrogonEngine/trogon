-- Select posts in order and preview the change with Lua tools.
function move(x, y, z, index)
  return x, y + (index - 1) * 0.2, z
end
