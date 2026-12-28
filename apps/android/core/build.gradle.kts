plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
}

// The server client, sign-in, downloads, the players' engines and the pages
// that are the same everywhere (profiles, subtitle style), shared by the TV
// and phone apps. Packages keep the TV app's names.
android {
    namespace = "com.wrentv.core"
    compileSdk {
        version = release(37)
    }

    defaultConfig {
        minSdk = 26
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    buildFeatures {
        compose = true
    }
}

dependencies {
    api(platform(libs.androidx.compose.bom))
    api(libs.androidx.compose.runtime)
    api(libs.androidx.compose.ui)
    api(libs.androidx.compose.foundation)
    api(libs.androidx.activity.compose)
    api(libs.androidx.compose.material.icons.extended)
    api(libs.coil.compose)
    api(libs.androidx.core.ktx)
    api(libs.media3.exoplayer)
    api(libs.media3.exoplayer.hls)
    api(libs.okhttp)
    api(libs.kotlinx.serialization.json)
    api(libs.kotlinx.coroutines.android)
}
