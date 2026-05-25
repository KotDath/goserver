from conan import ConanFile

class Application(ConanFile):
    settings = "os", "compiler", "arch", "build_type"
    generators = "VirtualBuildEnv", "PkgConfigDeps", "CMakeDeps"

    requires = ("llama-cpp/b9310@aurora",)

    def build_requirements(self):
        self.tool_requires("go/1.26.2@aurora")
