plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

android {
    namespace = "dev.vane"
    compileSdk = 35

    defaultConfig {
        applicationId = "dev.vane.android"
        minSdk = 29
        targetSdk = 35
        versionCode = 20
        versionName = "2.0.0-alpha.1"
        // Core dev profile (isolated mixed port / data profile), decoupled from isDebuggable so the
        // R8-optimized devRelease keeps the exact same core profile as the debug install.
        buildConfigField("boolean", "VANE_DEV_PROFILE", "false")

        ndk {
            abiFilters += "arm64-v8a"
        }
    }

    buildFeatures {
        compose = true
        aidl = true
        buildConfig = true
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }

    packaging {
        jniLibs {
            // Store 16 KB page-aligned libgojni.so uncompressed on 16 KB ZIP boundaries.
            useLegacyPackaging = false
        }
    }

    sourceSets {
        getByName("main") {
            java.srcDirs("src/main/kotlin")
            aidl.srcDirs("src/main/aidl")
            assets.srcDirs("src/main/assets")
        }
        getByName("test") {
            java.srcDirs("src/test/kotlin")
        }
    }

    testOptions {
        unitTests.isReturnDefaultValues = true
    }

    val signingKeystorePath = System.getenv("VANE_KEYSTORE_PATH")?.takeIf { it.isNotBlank() }
    val signingStorePassword = System.getenv("VANE_STORE_PASSWORD")?.takeIf { it.isNotBlank() }
    val signingKeyAlias = System.getenv("VANE_KEY_ALIAS")?.takeIf { it.isNotBlank() }
    val signingKeyPassword = System.getenv("VANE_KEY_PASSWORD")?.takeIf { it.isNotBlank() }
    val signingKeystoreFile = signingKeystorePath?.let { file(it) }
    val hasFixedSigning = signingKeystoreFile?.isFile == true &&
        signingStorePassword != null &&
        signingKeyAlias != null &&
        signingKeyPassword != null

    signingConfigs {
        if (hasFixedSigning) {
            create("vane") {
                storeFile = signingKeystoreFile
                storePassword = signingStorePassword
                keyAlias = signingKeyAlias
                keyPassword = signingKeyPassword
            }
        }
    }

    buildTypes {
        debug {
            // Isolates Vane 2.0 debug package (dev.vane.android.dev) so it coexists safely
            // with active daily-driver dev.vane.android (v0.6.0) on Xiaomi 18 Fold.
            applicationIdSuffix = ".dev"
            resValue("string", "app_name", "Vane Dev")
            buildConfigField("boolean", "VANE_DEV_PROFILE", "true")
            if (hasFixedSigning) {
                signingConfig = signingConfigs.getByName("vane")
            }
        }
        release {
            isMinifyEnabled = false
            isShrinkResources = false
            resValue("string", "app_name", "Vane")
            if (hasFixedSigning) {
                signingConfig = signingConfigs.getByName("vane")
            }
        }
        // R8-optimized isolated package (dev.vane.android.dev): no debuggable Compose hooks,
        // full inlining. Signed exactly like `debug` so `adb install -r` upgrades in place
        // and keeps existing subscriptions/config data.
        create("devRelease") {
            initWith(getByName("release"))
            applicationIdSuffix = ".dev"
            resValue("string", "app_name", "Vane Dev")
            buildConfigField("boolean", "VANE_DEV_PROFILE", "true")
            isDebuggable = false
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            signingConfig = if (hasFixedSigning) signingConfigs.getByName("vane") else signingConfigs.getByName("debug")
            matchingFallbacks += listOf("release", "debug")
        }
    }
}

dependencies {
    implementation(files("libs/vane-core.aar"))

    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.appcompat:appcompat:1.7.0")
    implementation("androidx.activity:activity-ktx:1.9.3")
    implementation("androidx.activity:activity-compose:1.9.3")

    implementation(platform("androidx.compose:compose-bom:2024.12.01"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.ui:ui-graphics")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.material:material-icons-core")

    implementation("androidx.lifecycle:lifecycle-runtime-ktx:2.8.7")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.8.7")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.8.7")

    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")

    testImplementation("junit:junit:4.13.2")
    testImplementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.9.0")
}
