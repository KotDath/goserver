from conan import ConanFile

class Application(ConanFile):
    settings = "os", "compiler", "arch", "build_type"
    generators = "VirtualBuildEnv"

    def build_requirements(self):
        self.tool_requires("go/1.26.2@aurora")
