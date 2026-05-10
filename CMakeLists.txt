cmake_minimum_required(VERSION 3.5)
project(ru.kotdath.goserver CXX)

find_package (Qt5 COMPONENTS Core Network Qml Gui Quick WebSockets LinguistTools REQUIRED)

include(FindPkgConfig)
pkg_search_module(AURORA auroraapp REQUIRED)
pkg_search_module(AURORA auroraapp_i18n REQUIRED)

set(CMAKE_AUTOMOC ON)
set(CMAKE_INCLUDE_CURRENT_DIR ON)


set(short_name goserver)

file(GLOB TsFiles "translations/*.ts")
qt5_add_translation(QmFiles ${TsFiles})

set(SOURCES
    qml/${short_name}.qml
    qml/cover/DefaultCoverPage.qml
    qml/pages/AboutPage.qml
    qml/pages/MainPage.qml
    src/main.cpp
)

set(CMAKE_SKIP_RPATH FALSE)
set(CMAKE_BUILD_WITH_INSTALL_RPATH TRUE)
set(CMAKE_INSTALL_RPATH "${CMAKE_INSTALL_PREFIX}/share/${PROJECT_NAME}/lib")

add_executable(${PROJECT_NAME} ${SOURCES} ${QmFiles})
target_compile_definitions(${PROJECT_NAME} PRIVATE
    $<$<OR:$<CONFIG:Debug>,$<CONFIG:RelWithDebInfo>>:QT_QML_DEBUG>
)
target_include_directories(${PROJECT_NAME} PRIVATE
    $<BUILD_INTERFACE:
    ${AURORA_INCLUDE_DIRS}
>)
target_link_libraries(${PROJECT_NAME} PRIVATE
    Qt5::Quick
    Qt5::WebSockets
    ${AURORA_LDFLAGS}
)

find_program(GO_EXECUTABLE go REQUIRED)

set(GO_SERVER_BINARY "goserver-bin")
set(GO_SERVER_SOURCE_DIR "${CMAKE_CURRENT_SOURCE_DIR}/server")
set(GO_SERVER_OUTPUT "${CMAKE_CURRENT_BINARY_DIR}/${GO_SERVER_BINARY}")

file(GLOB_RECURSE GoSourceFiles "${GO_SERVER_SOURCE_DIR}/*.go")

add_custom_command(
    OUTPUT ${GO_SERVER_OUTPUT}
    COMMAND ${GO_EXECUTABLE} build -o ${GO_SERVER_OUTPUT} .
    WORKING_DIRECTORY ${GO_SERVER_SOURCE_DIR}
    DEPENDS
        ${GO_SERVER_SOURCE_DIR}/go.mod
        ${GoSourceFiles}
    COMMENT "Building Go server"
)

add_custom_target(go-server ALL DEPENDS ${GO_SERVER_OUTPUT})

install(TARGETS ${PROJECT_NAME}
    RUNTIME DESTINATION ${CMAKE_INSTALL_BINDIR}
)
install(DIRECTORY qml
    DESTINATION share/${PROJECT_NAME}
)
install(PROGRAMS ${GO_SERVER_OUTPUT}
    DESTINATION ${CMAKE_INSTALL_PREFIX}/libexec/${PROJECT_NAME}
    RENAME ${GO_SERVER_BINARY}
)

foreach(_file IN LISTS QmFiles)
    get_filename_component(_filename "${_file}" NAME)
    string(REPLACE "${short_name}" "${PROJECT_NAME}" _full_filename "${_filename}")
    install(FILES ${_file} DESTINATION share/${PROJECT_NAME}/translations RENAME ${_full_filename})
endforeach()

set(IconSize 86x86 108x108 128x128 172x172)
foreach(_size IN LISTS IconSize)
    install(FILES icons/${_size}/${PROJECT_NAME}.png DESTINATION share/icons/hicolor/${_size}/apps)
endforeach()

install(FILES ${PROJECT_NAME}.desktop
    DESTINATION share/applications
)

# Get the other files reachable from the project tree in Qt Creator
file(GLOB_RECURSE IconFiles "icons" "*.png")
file(GLOB_RECURSE GoFiles "server/*.go" "server/go.mod")
file(GLOB_RECURSE QmlFiles "qml/*.qml")

add_custom_target(distfiles
    SOURCES
        conanfile.py
        ${GoFiles}
        ${QmlFiles}
        ${PROJECT_NAME}.desktop
        rpm/${PROJECT_NAME}.spec
        rpm/${PROJECT_NAME}.changes.in
        rpm/${PROJECT_NAME}.changes.run.in
        ${TsFiles}
        ${IconFiles})

file(WRITE "${CMAKE_BINARY_DIR}/QtCreatorDeployment.txt"
    "${CMAKE_INSTALL_PREFIX}
${CMAKE_BINARY_DIR}/${PROJECT_NAME}:bin
")
