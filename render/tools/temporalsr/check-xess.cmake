# Run with cmake -DXESS_SDK=C:/SDKs/xess -P check-xess.cmake.
cmake_minimum_required(VERSION 3.20)

function(check_xess_result log)
  # The Go test runner also exits successfully if the provider is missing
  # or if the binary contains no matching test.
  if("${log}" MATCHES "--- (FAIL|SKIP): TestNativeSuperResolution")
    message(FATAL_ERROR "The XeSS test failed or was skipped")
  endif()
  foreach(marker IN ITEMS
      "backend=vulkan type=(discrete|integrated)-gpu adapter="
      "start and end pixels"
      "second view, HDR10 red in nits"
      "--- PASS: TestNativeSuperResolution/XESS [(]"
      "(^|\n)PASS[\r\n]*$")
    if(NOT "${log}" MATCHES "${marker}")
      message(FATAL_ERROR "Incomplete XeSS test result. Missing ${marker}")
    endif()
  endforeach()
endfunction()

# Read a saved log on any host without loading a bridge or running a binary.
if(DEFINED CHECK_LOG)
  file(READ "${CHECK_LOG}" output)
  check_xess_result("${output}")
  message(STATUS "The log contains the expected XeSS test results")
  return()
endif()

if(NOT CMAKE_HOST_WIN32)
  message(FATAL_ERROR "Run the live XeSS check on Windows x64")
endif()
if(NOT XESS_SDK OR NOT EXISTS "${XESS_SDK}/bin/libxess.dll" OR
   NOT EXISTS "${XESS_SDK}/inc/xess/xess_vk.h")
  message(FATAL_ERROR "Set -DXESS_SDK to a complete local Intel XeSS SDK")
endif()
get_filename_component(sdk "${XESS_SDK}" ABSOLUTE)
set(here "${CMAKE_CURRENT_LIST_DIR}")
if(NOT EXISTS "${here}/render.test.exe" AND NOT EXISTS "${here}/../../native_upscale_test.go")
  message(FATAL_ERROR "Run from a renderer checkout or extract the complete Windows test kit")
endif()
string(RANDOM LENGTH 10 suffix)
set(build "${CMAKE_CURRENT_BINARY_DIR}/trogon-xess-${suffix}")
message(STATUS "Writing bridge and results to ${build}")
execute_process(COMMAND "${CMAKE_COMMAND}" -S "${here}" -B "${build}" -A x64
  "-DXESS_SDK=${sdk}" COMMAND_ERROR_IS_FATAL ANY)
execute_process(COMMAND "${CMAKE_COMMAND}" --build "${build}" --config Release
  --target trogon_xess COMMAND_ERROR_IS_FATAL ANY)

set(run "${build}/Release")
set(bridge "${run}/trogon_xess.dll")
if(NOT EXISTS "${bridge}")
  message(FATAL_ERROR "Missing bridge at ${bridge}. Use a Visual Studio x64 generator.")
endif()
file(COPY "${sdk}/bin/libxess.dll" DESTINATION "${run}")
if(EXISTS "${here}/render.test.exe")
  file(COPY "${here}/render.test.exe" DESTINATION "${run}")
else()
  execute_process(COMMAND "${CMAKE_COMMAND}" -E env CGO_ENABLED=0
    go test -c -o "${run}/render.test.exe" .
    WORKING_DIRECTORY "${here}/../.." COMMAND_ERROR_IS_FATAL ANY)
endif()
execute_process(COMMAND "${CMAKE_COMMAND}" -E env GOD3_GFX_BACKEND=vulkan
  "TROGON_XESS=${bridge}" "${run}/render.test.exe" -test.v -test.timeout=5m
  "-test.run=^TestNativeSuperResolution$/^XESS$"
  WORKING_DIRECTORY "${run}" RESULT_VARIABLE status
  OUTPUT_VARIABLE output ERROR_VARIABLE errors)
file(WRITE "${build}/xess.log" "${output}")
file(WRITE "${build}/driver.log" "${errors}")
message("${output}${errors}")
if(NOT "${status}" STREQUAL "0")
  message(FATAL_ERROR "XeSS test failed with ${status}. See ${build}")
endif()
check_xess_result("${output}")
message(STATUS "XeSS checks passed. Results in ${build}")
