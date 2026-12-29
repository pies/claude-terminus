# The QR scanner (ML Kit) makes these by their names, from the manifest: without their constructors
# it closes the app when it starts.
-keep class * implements com.google.firebase.components.ComponentRegistrar { <init>(); }
