plugins { id("com.android.application"); id("org.jetbrains.kotlin.android") }
val otaKey = providers.environmentVariable("ANDROID_OTA_PUBLIC_KEY").orElse("").get()
require(otaKey.isEmpty() || otaKey.matches(Regex("^[A-Za-z0-9+/=]{1,512}$")))
android {
 buildFeatures { buildConfig = true }
 namespace = "com.nabuxai.commander.android"
 compileSdk = 35
 defaultConfig { applicationId = "com.nabuxai.commander.android"; minSdk = 26; targetSdk = 35; versionCode = 703; versionName = "0.7.0-beta.3"; buildConfigField("String", "ANDROID_OTA_PUBLIC_KEY", "\"$otaKey\"") }
 compileOptions { sourceCompatibility = JavaVersion.VERSION_17; targetCompatibility = JavaVersion.VERSION_17 }
 kotlinOptions { jvmTarget = "17" }
}
