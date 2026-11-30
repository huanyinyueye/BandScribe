cmake_minimum_required(VERSION 3.20)
project(bsdsp C CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

set(SOXR_SOURCE_DIR "" CACHE PATH "libsoxr source tree (dofuuz/soxr, the commit python-soxr 1.1.0 pins)")
if(NOT EXISTS "${SOXR_SOURCE_DIR}/CMakeLists.txt")
  message(FATAL_ERROR "SOXR_SOURCE_DIR must point at a libsoxr checkout; run build.ps1")
endif()

# Same libsoxr options as python-soxr 1.1.0, but shared: libsoxr is LGPL-2.1 and stays a separate DLL.
set(BUILD_TESTS OFF CACHE BOOL "" FORCE)
set(WITH_OPENMP OFF CACHE BOOL "" FORCE)
set(WITH_LSR_BINDINGS OFF CACHE BOOL "" FORCE)
set(BUILD_SHARED_LIBS ON CACHE BOOL "" FORCE)
add_subdirectory("${SOXR_SOURCE_DIR}" soxr)

add_library(bsdsp SHARED src/api.cpp src/spectral.cpp src/features.cpp src/constantq.cpp src/subroformer.cpp)
target_include_directories(bsdsp PRIVATE include third_party "${SOXR_SOURCE_DIR}/src")
target_compile_definitions(bsdsp PRIVATE BSDSP_BUILD _USE_MATH_DEFINES POCKETFFT_NO_MULTITHREADING)
target_link_libraries(bsdsp PRIVATE soxr)
if(MSVC)
  target_compile_options(bsdsp PRIVATE /W3 /fp:precise /utf-8)
endif()
