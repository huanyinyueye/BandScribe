cmake_minimum_required(VERSION 3.20)
project(bsinfer CXX)

add_library(bsinfer SHARED run.cpp)
target_compile_features(bsinfer PRIVATE cxx_std_17)
target_include_directories(bsinfer PRIVATE "${ORT_INCLUDE}" "${DML_INCLUDE}")
target_link_libraries(bsinfer PRIVATE "${ORT_LIBRARY}")
target_compile_options(bsinfer PRIVATE /W4 /utf-8)
