pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    // One place where versions are decided. A module that added its own repository would
    // resolve a different artifact for the same coordinate, which is the kind of
    // difference that only shows up in a release build.
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
    }
}

rootProject.name = "VaneAndroid"
include(":app")
