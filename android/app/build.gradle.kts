plugins {
  alias(libs.plugins.android.application)
  alias(libs.plugins.compose.compiler)
  alias(libs.plugins.kotlin.serialization)
}

android {
  namespace = "pl.ninozaur.terminus"
  compileSdk = 37
  defaultConfig {
    applicationId = "pl.ninozaur.terminus"
    minSdk = 29 // TLS 1.3, which the server wants
    targetSdk = 37
    versionCode = providers.gradleProperty("code").orNull?.toInt() ?: 1 // publish.sh: the minutes since 1970
    versionName = "0.1" + (providers.gradleProperty("built").orNull?.let { " ($it)" } ?: "")
  }
  // All builds have the same key, else Android takes none as an update of another. It is not in git:
  // without it, the debug key of this computer is used.
  val store = providers.gradleProperty("ninozaurUploadStoreFile").orNull
  if (store != null) signingConfigs.create("release") {
    storeFile = file(store)
    storePassword = providers.gradleProperty("ninozaurUploadPassword").get()
    keyAlias = providers.gradleProperty("ninozaurUploadKeyAlias").get()
    keyPassword = providers.gradleProperty("ninozaurUploadPassword").get()
  }
  val signing = signingConfigs.findByName("release") ?: signingConfigs.getByName("debug")
  buildTypes {
    debug { signingConfig = signing }
    release {
      signingConfig = signing
      isMinifyEnabled = true
      isShrinkResources = true
      proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
    }
  }
  compileOptions {
    sourceCompatibility = JavaVersion.VERSION_21
    targetCompatibility = JavaVersion.VERSION_21
  }
  buildFeatures { compose = true }
}

kotlin { jvmToolchain(21) }

dependencies {
  implementation(platform(libs.compose.bom))
  implementation(libs.core)
  implementation(libs.activity.compose)
  implementation(libs.lifecycle.compose)
  implementation(libs.lifecycle.process)
  implementation(libs.compose.ui)
  implementation(libs.compose.material3)
  implementation(libs.coroutines)
  implementation(libs.serialization)
  implementation(libs.commonmark)
  implementation(libs.commonmark.tables)
  implementation(libs.commonmark.strikethrough)
  implementation(libs.scanner)
  testImplementation(libs.junit)
}
