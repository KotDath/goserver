Name:       ru.kotdath.goserver
Summary:    GoServer
Version:    0.1
Release:    1
License:    BSD-3-Clause
URL:        https://auroraos.ru
Source0:    %{name}-%{version}.tar.bz2

%define __provides_exclude_from ^%{_datadir}/%{name}/lib/.*$
%define __requires_exclude ^(libgomp.*|libz.*|libllama.*|libggml.*|libcommon.*|libcurl.*|libssl.*|libcrypto.*)$

Requires:   sailfishsilica-qt5 >= 0.10.9
BuildRequires:  pkgconfig(auroraapp)
BuildRequires:  pkgconfig(Qt5Core)
BuildRequires:  pkgconfig(Qt5Qml)
BuildRequires:  pkgconfig(Qt5Quick)
BuildRequires:  pkgconfig(Qt5WebSockets)
BuildRequires:  cmake
BuildRequires:  ninja
BuildRequires:  conan

%description
Aurora OS app with bundled Go HTTP server

%prep
%autosetup

%build
CONAN_LIB_DIR="%{_builddir}/conan-libs/"
%{set_build_flags}
rm -f "$CONAN_LIB_DIR/conanrun.sh"
conan-install-if-modified --source-folder="%{_sourcedir}/.." --output-folder="$CONAN_LIB_DIR" -vwarning
PKG_CONFIG_PATH="$CONAN_LIB_DIR":$PKG_CONFIG_PATH
export PKG_CONFIG_PATH
if [ -f "$CONAN_LIB_DIR/conanbuild.sh" ]; then
    . "$CONAN_LIB_DIR/conanbuild.sh"
fi

%cmake -GNinja
%ninja_build

%install
%ninja_install

GO_SERVER="%{buildroot}%{_libexecdir}/%{name}/goserver-bin"
LLAMA_SERVER="%{buildroot}%{_libexecdir}/%{name}/llama-server"
CONAN_LIB_DIR="%{_builddir}/conan-libs/"
SHARED_LIBRARIES="%{buildroot}%{_datadir}/%{name}/lib"
mkdir -p "$SHARED_LIBRARIES"
if [ ! -x "$LLAMA_SERVER" ]; then
    LLAMA_CPP_PC="$CONAN_LIB_DIR/llama-cpp.pc"
    if [ -f "$LLAMA_CPP_PC" ]; then
        LLAMA_CPP_PREFIX="$(sed -n 's/^prefix=//p' "$LLAMA_CPP_PC" | head -n1)"
        LLAMA_SERVER_SOURCE="$LLAMA_CPP_PREFIX/bin/llama-server"
        if [ -x "$LLAMA_SERVER_SOURCE" ]; then
            mkdir -p "$(dirname "$LLAMA_SERVER")"
            cp -f "$LLAMA_SERVER_SOURCE" "$LLAMA_SERVER"
            chmod 0755 "$LLAMA_SERVER"
        else
            echo "llama-server not found at $LLAMA_SERVER_SOURCE" >&2
            echo "Contents of $LLAMA_CPP_PREFIX/bin:" >&2
            ls -la "$LLAMA_CPP_PREFIX/bin" >&2 || true
            echo "Executables in $LLAMA_CPP_PREFIX:" >&2
            find "$LLAMA_CPP_PREFIX" -maxdepth 3 -type f -perm /111 -print >&2 || true
            exit 1
        fi
    else
        echo "llama-cpp.pc not found in $CONAN_LIB_DIR" >&2
        exit 1
    fi
fi
if [ -x "$GO_SERVER" ]; then
    conan-deploy-libraries "$GO_SERVER" "$CONAN_LIB_DIR" "$SHARED_LIBRARIES" || :
fi
if [ -x "$LLAMA_SERVER" ]; then
    conan-deploy-libraries "$LLAMA_SERVER" "$CONAN_LIB_DIR" "$SHARED_LIBRARIES"
fi
if [ -d "%{_libdir}" ]; then
    cp -rf %{_libdir}/libgomp* "$SHARED_LIBRARIES" 2>/dev/null || :
fi

%files
%defattr(-,root,root,-)
%{_bindir}/%{name}
%{_libexecdir}/%{name}/goserver-bin
%{_libexecdir}/%{name}/llama-server
%defattr(644,root,root,-)
%{_datadir}/%{name}/qml
%{_datadir}/%{name}/models
%{_datadir}/%{name}/lib
%{_datadir}/%{name}/translations
%{_datadir}/applications/%{name}.desktop
%{_datadir}/icons/hicolor/*/apps/%{name}.png
