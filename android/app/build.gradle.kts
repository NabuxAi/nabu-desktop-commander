plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

val play = providers.gradleProperty("playBuild").orNull == "true"
val storeBuild = providers.gradleProperty("storeVersionCode").orNull?.let {
    require(play && it.matches(Regex("[1-9][0-9]{2,9}")) && it.toLong() in 707L..2100000000L) {
        "A store build requires -PplayBuild=true and a version code from 707 to 2100000000"
    }
    it.toInt()
}
val otaKey = if (play) "" else providers.environmentVariable("ANDROID_OTA_PUBLIC_KEY").orElse("").get()
require(otaKey.isEmpty() || otaKey.matches(Regex("^[A-Za-z0-9+/=]{1,512}$")))
val signingInputs = listOf("NABU_ANDROID_STORE", "NABU_ANDROID_ALIAS", "NABU_ANDROID_STORE_PASSWORD", "NABU_ANDROID_KEY_PASSWORD")
    .associateWith { providers.environmentVariable(it).orNull }
val hasSigning = signingInputs.values.any { !it.isNullOrBlank() }
require(!hasSigning || signingInputs.values.all { !it.isNullOrBlank() }) { "Incomplete Android signing settings" }

android {
    namespace = "com.nabuxai.commander.android"
    compileSdk = 36
    buildFeatures { buildConfig = true }
    defaultConfig {
        applicationId = "com.nabuxai.commander.android"
        minSdk = 26
        targetSdk = 36
        versionCode = 706
        versionName = "0.7.0-beta.6"
        if (storeBuild != null) {
            versionCode = storeBuild
            versionName = "0.7.0"
        }
        buildConfigField("String", "ANDROID_OTA_PUBLIC_KEY", "\"$otaKey\"")
    }
    if (play) sourceSets.getByName("release").manifest.srcFile("src/play/AndroidManifest.xml")
    if (hasSigning) {
        signingConfigs.create("publisher") {
            storeFile = file(requireNotNull(signingInputs["NABU_ANDROID_STORE"]))
            storePassword = signingInputs["NABU_ANDROID_STORE_PASSWORD"]
            keyAlias = signingInputs["NABU_ANDROID_ALIAS"]
            keyPassword = signingInputs["NABU_ANDROID_KEY_PASSWORD"]
        }
        buildTypes.getByName("release").signingConfig = signingConfigs.getByName("publisher")
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }
}
